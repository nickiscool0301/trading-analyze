package postgres_test

import (
	"context"
	"testing"
	"time"

	"trading-analyze/internal/domain"
)

func TestRepositoryPersistsRelatedRecordsAndNullableFields(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepository(t)
	issuer := repoIssuer(t, repo)
	source, err := repo.UpsertSource(ctx, domain.Source{ID: "hose", IssuerID: issuer.ID, OwnerKind: domain.SourceExchange, Name: "HOSE", SeedURL: "https://hose.vn", AdapterKind: domain.AdapterHOSEDisclosures, Cadence: "daily", AllowedArtifactHosts: []string{"hose.vn"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}

	snapshot, err := repo.CreateUniverseSnapshot(ctx, domain.UniverseSnapshot{Name: "VN30", AnnouncedAt: time.Now().UTC(), EffectiveFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), EvidenceURL: "https://hose.vn/vn30", EvidenceSHA256: "evidence", Canonical: true, Members: []domain.Issuer{{ID: issuer.ID}}})
	if err != nil || snapshot.ID == "" {
		t.Fatalf("snapshot: %#v %v", snapshot, err)
	}

	candidate, err := repo.UpsertCandidate(ctx, domain.Candidate{SourceID: source.ID, IssuerID: issuer.ID, LandingURL: "https://hose.vn/a", ArtifactURL: "https://hose.vn/a.pdf", OriginalTitle: "Annual report", Metadata: map[string]any{"page": 1}})
	if err != nil {
		t.Fatal(err)
	}
	report, err := repo.UpsertFinancialReport(ctx, domain.FinancialReport{IssuerID: issuer.ID, FiscalPeriodEnd: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), PeriodKind: domain.PeriodAnnual, ReportType: domain.ReportFinancialStatement, Scope: domain.ScopeConsolidated, Assurance: domain.AssuranceAudited})
	if err != nil {
		t.Fatal(err)
	}
	revision, err := repo.CreateRevision(ctx, domain.ReportRevision{FinancialReportID: report.ID, RevisionKind: domain.RevisionOriginal})
	if err != nil {
		t.Fatal(err)
	}
	object, err := repo.UpsertStoredObject(ctx, domain.StoredObject{SHA256: "object", MediaType: "application/pdf", ByteLength: 12, ObjectKey: "object.pdf", ScanStatus: "clean"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RecordQuarantineObject(ctx, domain.QuarantineObject{SHA256: "quarantine", ObjectKey: "quarantine.pdf", ByteLength: 9, Reason: "test"}); err != nil {
		t.Fatal(err)
	}
	document, err := repo.CreateDocument(ctx, domain.Document{ReportRevisionID: revision.ID, ObjectSHA256: object.SHA256, Language: domain.LanguageVietnamese})
	if err != nil {
		t.Fatal(err)
	}
	publication, err := repo.CreatePublication(ctx, domain.Publication{SourceID: source.ID, DocumentID: document.ID, LandingURL: "https://hose.vn/a", ArtifactURL: "https://hose.vn/a.pdf", FinalURL: "https://hose.vn/a.pdf", RetrievedAt: time.Now().UTC(), OriginalTitle: "Annual report"})
	if err != nil || publication.ID == "" {
		t.Fatalf("publication: %#v %v", publication, err)
	}

	run, err := repo.StartRun(ctx, domain.CollectionRun{SourceID: source.ID, WindowStart: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), WindowEnd: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), StartedAt: time.Now().UTC(), Status: domain.RunRunning})
	if err != nil {
		t.Fatal(err)
	}
	finished := time.Now().UTC()
	run.Status, run.FinishedAt, run.PageFingerprint = domain.RunSucceeded, &finished, "page"
	run.Cursor = map[string]any{"next": 2}
	run, err = repo.FinishRun(ctx, run)
	if err != nil || run.Status != domain.RunSucceeded || run.IssuerID != "" {
		t.Fatalf("finished run: %#v %v", run, err)
	}

	gap, err := repo.UpsertCoverageGap(ctx, domain.CoverageGap{IssuerID: issuer.ID, FiscalPeriodEnd: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), PeriodKind: domain.PeriodAnnual, Scope: domain.ScopeSeparate, Assurance: domain.AssuranceAudited, Reason: domain.GapMissingReport, Status: domain.GapOpen})
	if err != nil {
		t.Fatal(err)
	}
	caseRecord, err := repo.CreateReviewCase(ctx, domain.ReviewCase{Kind: domain.ReviewCoverageGap, Status: domain.ReviewOpen, Details: map[string]any{"candidate": candidate.ID}, CoverageGapID: gap.ID})
	if err != nil || caseRecord.ID == "" || caseRecord.SourceID != "" || caseRecord.IssuerID != "" {
		t.Fatalf("review case: %#v %v", caseRecord, err)
	}
}
