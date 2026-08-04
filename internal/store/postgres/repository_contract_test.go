package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/coverage"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/store/postgres"
	"trading-analyze/internal/testutil"
)

func TestRepositoryPersistsRelatedRecordsAndNullableFields(t *testing.T) {
	ctx := context.Background()
	repo, db := newTestRepositoryAndPool(t)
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

	snapshot, snapshotErr := repo.CreateUniverseSnapshot(ctx, domain.UniverseSnapshot{Name: "Run Snapshot", AnnouncedAt: time.Date(2024, 12, 1, 0, 0, 0, 0, time.UTC), EffectiveFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), EvidenceURL: "https://hose.vn/snapshot", EvidenceSHA256: "run-snapshot", EvidenceObjectKey: "run-snapshot-key", Members: []domain.Issuer{{ID: issuer.ID}}})
	if snapshotErr != nil {
		t.Fatal(snapshotErr)
	}
	run, err := repo.StartRun(ctx, snapshot, source, domain.Issuer{ID: issuer.ID}, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	finished := time.Now().UTC()
	run.Status, run.FinishedAt, run.PageFingerprint = domain.RunSucceeded, &finished, "page"
	run.Cursor = map[string]any{"next": 2}
	if err = repo.FinishRun(ctx, run, run.Summary, nil); err != nil {
		t.Fatalf("finish run: %v", err)
	}
	if run.Status != domain.RunSucceeded || run.IssuerID != issuer.ID {
		t.Fatalf("finished run: %#v %v", run, err)
	}
	var linkedSnapshot string
	if err := db.QueryRow(ctx, "SELECT universe_snapshot_id::text FROM collection_runs WHERE id=$1", run.ID).Scan(&linkedSnapshot); err != nil {
		t.Fatal(err)
	}
	if linkedSnapshot != snapshot.ID {
		t.Fatalf("run snapshot = %q, want %q", linkedSnapshot, snapshot.ID)
	}
	if _, err := db.Exec(ctx, "UPDATE universe_snapshots SET evidence_sha256='mutated' WHERE id=$1", snapshot.ID); err == nil {
		t.Fatal("used universe snapshot mutation succeeded")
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

func TestIssuerAtIncludesResolvedTicker(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepository(t)
	issuer := repoIssuer(t, repo)
	asOf := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := repo.CreateUniverseSnapshot(ctx, domain.UniverseSnapshot{Name: "VN30", AnnouncedAt: asOf.AddDate(0, 0, -1), EffectiveFrom: asOf, EvidenceURL: "https://hose.vn/vn30", EvidenceSHA256: "evidence", EvidenceObjectKey: "evidence-key", Canonical: true, Members: []domain.Issuer{{ID: issuer.ID, Ticker: "HPG"}}}); err != nil {
		t.Fatal(err)
	}
	resolved, err := repo.IssuerAt(ctx, "HPG", asOf)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.ID != issuer.ID || resolved.Ticker != "HPG" {
		t.Fatalf("issuer at date = %#v, want ID %q and ticker HPG", resolved, issuer.ID)
	}
	for _, source := range []domain.Source{
		{ID: "issuer-source-by-ticker", Ticker: "HPG"},
		{ID: "issuer-source-by-id", IssuerID: issuer.ID},
	} {
		resolved, err := repo.SourceIssuer(ctx, source, asOf)
		if err != nil {
			t.Fatal(err)
		}
		if resolved.ID != issuer.ID || resolved.Ticker != "HPG" {
			t.Fatalf("source issuer = %#v, want ID %q and ticker HPG", resolved, issuer.ID)
		}
	}
}

func TestNaturalKeyConflictWithSuppliedIDFails(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepository(t)
	issuer := repoIssuer(t, repo)
	source, err := repo.UpsertSource(ctx, domain.Source{ID: "hose", IssuerID: issuer.ID, OwnerKind: domain.SourceExchange, Name: "HOSE", SeedURL: "https://hose.vn", AdapterKind: domain.AdapterHOSEDisclosures, Cadence: "daily", AllowedArtifactHosts: []string{"hose.vn"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}

	snapshot := domain.UniverseSnapshot{Name: "VN30", AnnouncedAt: time.Now().UTC(), EffectiveFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), EvidenceURL: "https://hose.vn/vn30", EvidenceSHA256: "evidence", Canonical: true}
	storedSnapshot, err := repo.CreateUniverseSnapshot(ctx, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.ID = storedSnapshot.ID
	if _, err := repo.CreateUniverseSnapshot(ctx, snapshot); err != nil {
		t.Fatalf("matching snapshot ID: %v", err)
	}
	snapshot.ID = "00000000-0000-0000-0000-000000000002"
	if _, err := repo.CreateUniverseSnapshot(ctx, snapshot); !errors.Is(err, postgres.ErrIdentityConflict) {
		t.Fatalf("expected snapshot identity conflict, got %v", err)
	}

	candidate := domain.Candidate{SourceID: source.ID, IssuerID: issuer.ID, LandingURL: "https://hose.vn/a", ArtifactURL: "https://hose.vn/a.pdf", OriginalTitle: "Annual report"}
	storedCandidate, err := repo.UpsertCandidate(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	candidate.ID = storedCandidate.ID
	if _, err := repo.UpsertCandidate(ctx, candidate); err != nil {
		t.Fatalf("matching candidate ID: %v", err)
	}
	candidate.ID = "00000000-0000-0000-0000-000000000003"
	if _, err := repo.UpsertCandidate(ctx, candidate); !errors.Is(err, postgres.ErrIdentityConflict) {
		t.Fatalf("expected candidate identity conflict, got %v", err)
	}

	report := domain.FinancialReport{IssuerID: issuer.ID, FiscalPeriodEnd: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), PeriodKind: domain.PeriodAnnual, ReportType: domain.ReportFinancialStatement, Scope: domain.ScopeConsolidated, Assurance: domain.AssuranceAudited}
	storedReport, err := repo.UpsertFinancialReport(ctx, report)
	if err != nil {
		t.Fatal(err)
	}
	report.ID = storedReport.ID
	if _, err := repo.UpsertFinancialReport(ctx, report); err != nil {
		t.Fatalf("matching financial report ID: %v", err)
	}
	report.ID = "00000000-0000-0000-0000-000000000004"
	if _, err := repo.UpsertFinancialReport(ctx, report); !errors.Is(err, postgres.ErrIdentityConflict) {
		t.Fatalf("expected financial report identity conflict, got %v", err)
	}

	revision := domain.ReportRevision{FinancialReportID: storedReport.ID, RevisionKind: domain.RevisionOriginal}
	storedRevision, err := repo.CreateRevision(ctx, revision)
	if err != nil {
		t.Fatal(err)
	}
	revision.ID = storedRevision.ID
	if _, err := repo.CreateRevision(ctx, revision); err != nil {
		t.Fatalf("matching revision ID: %v", err)
	}
	revision.ID = "00000000-0000-0000-0000-000000000005"
	if _, err := repo.CreateRevision(ctx, revision); !errors.Is(err, postgres.ErrIdentityConflict) {
		t.Fatalf("expected revision identity conflict, got %v", err)
	}

	object, err := repo.UpsertStoredObject(ctx, domain.StoredObject{SHA256: "object", MediaType: "application/pdf", ByteLength: 12, ObjectKey: "object.pdf", ScanStatus: "clean"})
	if err != nil {
		t.Fatal(err)
	}
	document, err := repo.CreateDocument(ctx, domain.Document{ReportRevisionID: storedRevision.ID, ObjectSHA256: object.SHA256, Language: domain.LanguageVietnamese})
	if err != nil {
		t.Fatal(err)
	}
	documentID := document.ID
	if _, err := repo.CreateDocument(ctx, document); err != nil {
		t.Fatalf("matching document ID: %v", err)
	}
	document.ID = "00000000-0000-0000-0000-000000000006"
	if _, err := repo.CreateDocument(ctx, document); !errors.Is(err, postgres.ErrIdentityConflict) {
		t.Fatalf("expected document identity conflict, got %v", err)
	}

	publication := domain.Publication{SourceID: source.ID, DocumentID: documentID, LandingURL: "https://hose.vn/a", ArtifactURL: "https://hose.vn/a.pdf", FinalURL: "https://hose.vn/a.pdf", RetrievedAt: time.Now().UTC(), OriginalTitle: "Annual report"}
	storedPublication, err := repo.CreatePublication(ctx, publication)
	if err != nil {
		t.Fatal(err)
	}
	publication.ID = storedPublication.ID
	if _, err := repo.CreatePublication(ctx, publication); err != nil {
		t.Fatalf("matching publication ID: %v", err)
	}
	publication.ID = "00000000-0000-0000-0000-000000000007"
	publication.DocumentID = storedPublication.DocumentID
	if _, err := repo.CreatePublication(ctx, publication); !errors.Is(err, postgres.ErrIdentityConflict) {
		t.Fatalf("expected publication identity conflict, got %v", err)
	}

	gap := domain.CoverageGap{IssuerID: issuer.ID, FiscalPeriodEnd: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), PeriodKind: domain.PeriodAnnual, Scope: domain.ScopeSeparate, Assurance: domain.AssuranceAudited, Reason: domain.GapMissingReport, Status: domain.GapOpen}
	storedGap, err := repo.UpsertCoverageGap(ctx, gap)
	if err != nil {
		t.Fatal(err)
	}
	gap.ID = storedGap.ID
	if _, err := repo.UpsertCoverageGap(ctx, gap); err != nil {
		t.Fatalf("matching coverage gap ID: %v", err)
	}
	gap.ID = "00000000-0000-0000-0000-000000000008"
	if _, err := repo.UpsertCoverageGap(ctx, gap); !errors.Is(err, postgres.ErrIdentityConflict) {
		t.Fatalf("expected coverage gap identity conflict, got %v", err)
	}
}

func TestEvidenceMutationsWaitForSharedAdvisoryLock(t *testing.T) {
	db := testutil.NewPostgres(t)
	defer db.Close()
	if err := postgres.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	repo := postgres.New(db)
	lockTx, err := db.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer lockTx.Rollback(context.Background())
	if _, err := lockTx.Exec(context.Background(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "trading-analyze:financial-report-evidence"); err != nil {
		t.Fatal(err)
	}

	issuer := domain.Issuer{ID: "00000000-0000-0000-0000-000000000001"}
	source := domain.Source{ID: "source", IssuerID: issuer.ID}
	mutations := []struct {
		name string
		call func(context.Context) error
	}{
		{"UpsertIssuer", func(ctx context.Context) error { _, err := repo.UpsertIssuer(ctx, issuer); return err }},
		{"UpsertSource", func(ctx context.Context) error { _, err := repo.UpsertSource(ctx, source); return err }},
		{"CreateUniverseSnapshot", func(ctx context.Context) error {
			_, err := repo.CreateUniverseSnapshot(ctx, domain.UniverseSnapshot{})
			return err
		}},
		{"SyncUniverse", func(ctx context.Context) error {
			_, err := repo.SyncUniverse(ctx, domain.UniverseSnapshot{})
			return err
		}},
		{"UpsertCandidate", func(ctx context.Context) error { _, err := repo.UpsertCandidate(ctx, domain.Candidate{}); return err }},
		{"UpsertFinancialReport", func(ctx context.Context) error {
			_, err := repo.UpsertFinancialReport(ctx, domain.FinancialReport{})
			return err
		}},
		{"CreateRevision", func(ctx context.Context) error {
			_, err := repo.CreateRevision(ctx, domain.ReportRevision{})
			return err
		}},
		{"UpsertStoredObject", func(ctx context.Context) error {
			_, err := repo.UpsertStoredObject(ctx, domain.StoredObject{})
			return err
		}},
		{"RecordQuarantineObject", func(ctx context.Context) error {
			_, err := repo.RecordQuarantineObject(ctx, domain.QuarantineObject{})
			return err
		}},
		{"CreateDocument", func(ctx context.Context) error { _, err := repo.CreateDocument(ctx, domain.Document{}); return err }},
		{"CreatePublication", func(ctx context.Context) error {
			_, err := repo.CreatePublication(ctx, domain.Publication{})
			return err
		}},
		{"PersistCandidate", func(ctx context.Context) error {
			_, err := repo.PersistCandidate(ctx, domain.CandidateRecord{})
			return err
		}},
		{"UpsertCoverageGap", func(ctx context.Context) error {
			_, err := repo.UpsertCoverageGap(ctx, domain.CoverageGap{})
			return err
		}},
		{"ReconcileCoverage", func(ctx context.Context) error {
			_, err := repo.ReconcileCoverage(ctx, "snapshot", time.Time{}, func(coverage.SnapshotData) (coverage.Summary, []coverage.Transition, error) {
				return coverage.Summary{}, nil, nil
			})
			return err
		}},
		{"CreateReviewCase", func(ctx context.Context) error { _, err := repo.CreateReviewCase(ctx, domain.ReviewCase{}); return err }},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			err := mutation.call(ctx)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected shared lock wait to honor deadline, got %v", err)
			}
		})
	}
}

func TestCreateUniverseSnapshotRollsBackSnapshotAndMemberships(t *testing.T) {
	ctx := context.Background()
	repo, db := newTestRepositoryAndPool(t)
	issuer := repoIssuer(t, repo)
	snapshot := domain.UniverseSnapshot{ID: "00000000-0000-0000-0000-000000000009", Name: "VN30 rollback", AnnouncedAt: time.Now().UTC(), EffectiveFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), EvidenceURL: "https://hose.vn/vn30", EvidenceSHA256: "rollback", Canonical: true, Members: []domain.Issuer{{ID: "00000000-0000-0000-0000-000000000099"}}}
	if _, err := repo.CreateUniverseSnapshot(ctx, snapshot); err == nil {
		t.Fatal("expected membership foreign-key failure")
	}
	var snapshots, memberships int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM universe_snapshots WHERE id=$1", snapshot.ID).Scan(&snapshots); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM universe_memberships WHERE snapshot_id=$1", snapshot.ID).Scan(&memberships); err != nil {
		t.Fatal(err)
	}
	if snapshots != 0 || memberships != 0 {
		t.Fatalf("transaction did not roll back: snapshots=%d memberships=%d", snapshots, memberships)
	}
	snapshot.Members = []domain.Issuer{{ID: issuer.ID}}
	if _, err := repo.CreateUniverseSnapshot(ctx, snapshot); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
}
