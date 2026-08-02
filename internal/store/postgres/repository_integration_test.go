package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"trading-analyze/internal/domain"
	"trading-analyze/internal/store/postgres"
	"trading-analyze/internal/testutil"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestUpsertFinancialReportIsIdempotent(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepository(t)
	issuer := repoIssuer(t, repo)
	report := domain.FinancialReport{
		IssuerID:        issuer.ID,
		FiscalPeriodEnd: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC),
		PeriodKind:      domain.PeriodAnnual,
		ReportType:      domain.ReportFinancialStatement,
		Scope:           domain.ScopeConsolidated,
		Assurance:       domain.AssuranceAudited,
	}

	first, err := repo.UpsertFinancialReport(ctx, report)
	if err != nil {
		t.Fatal(err)
	}
	second, err := repo.UpsertFinancialReport(ctx, report)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == "" || first.ID != second.ID {
		t.Fatalf("ids differ or are empty: %q %q", first.ID, second.ID)
	}
}

func TestPersistCandidateRejectsCrossReportSupersessionAtomically(t *testing.T) {
	ctx := context.Background()
	repo, db := newTestRepositoryAndPool(t)
	issuer := repoIssuer(t, repo)
	source, err := repo.UpsertSource(ctx, domain.Source{ID: "atomic-source", IssuerID: issuer.ID, OwnerKind: domain.SourceIssuerIR, Name: "IR", SeedURL: "https://issuer.example", AdapterKind: domain.AdapterHTML, Cadence: "daily", AllowedArtifactHosts: []string{"issuer.example"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	first, err := repo.UpsertFinancialReport(ctx, domain.FinancialReport{IssuerID: issuer.ID, FiscalPeriodEnd: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), PeriodKind: domain.PeriodAnnual, ReportType: domain.ReportFinancialStatement, Scope: domain.ScopeConsolidated, Assurance: domain.AssuranceAudited})
	if err != nil {
		t.Fatal(err)
	}
	second, err := repo.UpsertFinancialReport(ctx, domain.FinancialReport{IssuerID: issuer.ID, FiscalPeriodEnd: time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC), PeriodKind: domain.PeriodAnnual, ReportType: domain.ReportFinancialStatement, Scope: domain.ScopeConsolidated, Assurance: domain.AssuranceAudited})
	if err != nil {
		t.Fatal(err)
	}
	superseded, err := repo.CreateRevision(ctx, domain.ReportRevision{FinancialReportID: second.ID, RevisionKind: domain.RevisionOriginal})
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.PersistCandidate(ctx, domain.CandidateRecord{
		Report:      first,
		Revision:    domain.ReportRevision{FinancialReportID: first.ID, RevisionKind: domain.RevisionCorrection, SupersedesRevisionID: superseded.ID},
		Object:      domain.StoredObject{SHA256: "atomic-object", MediaType: "application/pdf", ByteLength: 1, ObjectKey: "atomic-object", ScanStatus: "clean"},
		Document:    domain.Document{ObjectSHA256: "atomic-object", Language: domain.LanguageVietnamese},
		Publication: domain.Publication{SourceID: source.ID, LandingURL: "https://issuer.example/report", ArtifactURL: "https://issuer.example/report.pdf", FinalURL: "https://issuer.example/report.pdf", RetrievedAt: time.Now().UTC(), OriginalTitle: "report"},
	})
	if !errors.Is(err, domain.ErrCrossReportSupersession) {
		t.Fatalf("expected cross-report conflict, got %v", err)
	}
	queries := map[string]string{
		"stored_objects": "SELECT count(*) FROM stored_objects WHERE sha256=$1",
		"documents":      "SELECT count(*) FROM documents WHERE object_sha256=$1",
		"publications":   "SELECT count(*) FROM publications p JOIN documents d ON d.id=p.document_id WHERE d.object_sha256=$1",
	}
	for table, query := range queries {
		var count int
		if err := db.QueryRow(ctx, query, "atomic-object").Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("%s retained %d rows after rollback", table, count)
		}
	}
	_, err = repo.PersistCandidate(ctx, domain.CandidateRecord{
		Report:      first,
		Revision:    domain.ReportRevision{FinancialReportID: first.ID, RevisionKind: domain.RevisionCorrection, SupersedesRevisionID: "00000000-0000-0000-0000-000000000099"},
		Object:      domain.StoredObject{SHA256: "missing-target-object", MediaType: "application/pdf", ByteLength: 1, ObjectKey: "missing-target-object", ScanStatus: "clean"},
		Document:    domain.Document{ObjectSHA256: "missing-target-object", Language: domain.LanguageVietnamese},
		Publication: domain.Publication{SourceID: source.ID, LandingURL: "https://issuer.example/missing", ArtifactURL: "https://issuer.example/missing.pdf", FinalURL: "https://issuer.example/missing.pdf", RetrievedAt: time.Now().UTC(), OriginalTitle: "missing target"},
	})
	if !errors.Is(err, domain.ErrMissingSupersededRevision) {
		t.Fatalf("expected missing superseded revision, got %v", err)
	}
}

func newTestRepository(t *testing.T) *postgres.Repository {
	t.Helper()
	repo, _ := newTestRepositoryAndPool(t)
	return repo
}

func newTestRepositoryAndPool(t *testing.T) (*postgres.Repository, *pgxpool.Pool) {
	t.Helper()
	db := testutil.NewPostgres(t)
	t.Cleanup(func() { db.Close() })
	if err := postgres.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if err := postgres.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return postgres.New(db), db
}

func repoIssuer(t *testing.T, repo *postgres.Repository) domain.Issuer {
	t.Helper()
	issuer, err := repo.UpsertIssuer(context.Background(), domain.Issuer{LegalName: "Test Issuer"})
	if err != nil {
		t.Fatal(err)
	}
	return issuer
}
