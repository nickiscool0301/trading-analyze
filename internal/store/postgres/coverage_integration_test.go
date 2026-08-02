package postgres_test

import (
	"context"
	"testing"
	"time"

	"trading-analyze/internal/coverage"
	"trading-analyze/internal/domain"
)

func TestCoverageRepositoryLoadsEvidenceAndAppliesTransitions(t *testing.T) {
	ctx := context.Background()
	repo, db := newTestRepositoryAndPool(t)
	issuer, err := repo.UpsertIssuer(ctx, domain.Issuer{LegalName: "Coverage Issuer", FiscalYearEndMonth: time.December, FiscalYearEndDay: 31, ExpectedScopes: []domain.ReportScope{domain.ScopeConsolidated}})
	if err != nil {
		t.Fatal(err)
	}
	source, err := repo.UpsertSource(ctx, domain.Source{ID: "coverage-source", IssuerID: issuer.ID, OwnerKind: domain.SourceIssuerIR, Name: "Issuer IR", SeedURL: "https://issuer.example/ir", AdapterKind: domain.AdapterHTML, Cadence: "daily", AllowedArtifactHosts: []string{"issuer.example"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := repo.CreateUniverseSnapshot(ctx, domain.UniverseSnapshot{Name: "Coverage", AnnouncedAt: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), EffectiveFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), EvidenceURL: "https://issuer.example/snapshot", EvidenceSHA256: "snapshot-sha", EvidenceObjectKey: "snapshot-key", Canonical: true, Members: []domain.Issuer{{ID: issuer.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	end := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	report, err := repo.UpsertFinancialReport(ctx, domain.FinancialReport{IssuerID: issuer.ID, FiscalPeriodEnd: end, PeriodKind: domain.PeriodAnnual, ReportType: domain.ReportFinancialStatement, Scope: domain.ScopeConsolidated, Assurance: domain.AssuranceAudited})
	if err != nil {
		t.Fatal(err)
	}
	revision, err := repo.CreateRevision(ctx, domain.ReportRevision{FinancialReportID: report.ID, RevisionKind: domain.RevisionOriginal, PublishedAt: ptrCoverage(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	object, err := repo.UpsertStoredObject(ctx, domain.StoredObject{SHA256: "coverage-sha", MediaType: "application/pdf", ByteLength: 10, ObjectKey: "coverage-key", ScanStatus: "clean"})
	if err != nil {
		t.Fatal(err)
	}
	document, err := repo.CreateDocument(ctx, domain.Document{ReportRevisionID: revision.ID, ObjectSHA256: object.SHA256, Language: domain.LanguageVietnamese})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreatePublication(ctx, domain.Publication{SourceID: source.ID, DocumentID: document.ID, LandingURL: "https://issuer.example/ir", ArtifactURL: "https://issuer.example/annual.pdf", FinalURL: "https://issuer.example/annual.pdf", RetrievedAt: time.Now().UTC(), OriginalTitle: "Bao cao tai chinh"}); err != nil {
		t.Fatal(err)
	}

	loaded, err := repo.LoadCoverage(ctx, snapshot.ID, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Snapshot.Members) != 1 || len(loaded.Evidence) != 1 || len(loaded.Evidence[0].Documents) != 1 || len(loaded.Evidence[0].Documents[0].Publications) != 1 {
		t.Fatalf("loaded=%+v", loaded)
	}
	summary, err := coverage.New(repo).Reconcile(ctx, snapshot.ID, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Verified != 1 || summary.Expectations != 5 {
		t.Fatalf("summary=%+v", summary)
	}
	var gaps int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM coverage_gaps WHERE issuer_id=$1", issuer.ID).Scan(&gaps); err != nil {
		t.Fatal(err)
	}
	if gaps != 5 {
		t.Fatalf("coverage gaps=%d, want 5", gaps)
	}
}

func ptrCoverage(value time.Time) *time.Time { return &value }
