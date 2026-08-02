package postgres_test

import (
	"context"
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
