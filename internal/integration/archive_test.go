package integration

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/adapters/composition"
	"trading-analyze/internal/adapters/hose"
	"trading-analyze/internal/adapters/ir"
	"trading-analyze/internal/classify"
	"trading-analyze/internal/collect"
	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/store/object"
	"trading-analyze/internal/store/postgres"
	"trading-analyze/internal/testutil"
	"trading-analyze/internal/validate"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestArchiveEndToEndIsIdempotentAndAuditable(t *testing.T) {
	env := startArchiveEnvironment(t)
	source := StartFirstPartyFixtureServer(t, []FixturePublication{
		{Title: "BCTC hop nhat Quy 1 nam 2025", Path: "/hpg-q1-2025-vi.pdf", Bytes: []byte("%PDF-1.7 q1 vi")},
		{Title: "BCTC hop nhat Quy 1 nam 2025 English", Path: "/hpg-q1-2025-en.pdf", Bytes: []byte("%PDF-1.7 q1 en")},
		{Title: "Dinh chinh BCTC hop nhat Quy 1 nam 2025", Path: "/hpg-q1-2025-correction.pdf", Bytes: []byte("%PDF-1.7 q1 corrected")},
	})
	fixtureSource := env.addSource(t, "fixture-ir", source.Server.URL+"/reports")
	first := env.run(t, fixtureSource)
	second := env.run(t, fixtureSource)
	if first.Verified != 3 || first.NewObjects != 3 || first.NewPublications != 3 {
		t.Fatalf("first run: %+v", first)
	}
	if second.NewObjects != 0 || second.NewPublications != 0 {
		t.Fatalf("second run not idempotent: %+v", second)
	}
	assertCounts(t, env.db, map[string]int{"financial_reports": 1, "report_revisions": 2, "stored_objects": 3, "documents": 3, "publications": 3})
	assertLanguagesLinkedToReport(t, env.db, env.issuer.ID)
	assertRevisionChain(t, env.db, env.issuer.ID)
	assertAllObjectsExist(t, env.db, env.store)

	duplicateSource := env.addSource(t, "fixture-hose", source.Server.URL+"/reports")
	duplicate := env.run(t, duplicateSource)
	if duplicate.NewObjects != 0 || duplicate.NewPublications != 3 {
		t.Fatalf("same bytes from second source: %+v", duplicate)
	}
	assertCounts(t, env.db, map[string]int{"stored_objects": 3, "documents": 3, "publications": 6})
}

type archiveEnvironment struct {
	db        *pgxpool.Pool
	issuer    domain.Issuer
	store     *object.Store
	collector *collect.Service
	repo      *postgres.Repository
	clam      *testutil.ClamAVServer
}

func startArchiveEnvironment(t *testing.T) *archiveEnvironment {
	t.Helper()
	db := testutil.NewPostgres(t)
	t.Cleanup(db.Close)
	ctx := context.Background()
	if err := postgres.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	client, _ := testutil.NewMinIO(t)
	suffix := strings.ToLower(strings.ReplaceAll(t.Name(), "/", "-"))
	store, err := object.NewWithClient(ctx, client, "verified-"+suffix, "quarantine-"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	clam := testutil.NewClamAV(t)
	cfg := config.Config{CrawlerContact: "integration@example.invalid", PerHostRPS: 1000, PerHostConcurrency: 2, MaxDocumentBytes: 1 << 20}
	fetcher := fetch.New(cfg, fetch.WithHTTPClient(http.DefaultClient), fetch.WithRobotsDisabled(), fetch.WithMaxAttempts(1))
	registry, err := composition.NewRegistry(composition.Dependencies{Fetcher: fetcher, Renderer: staticRenderer{}, DisclosureBrowser: staticDisclosureBrowser{}})
	if err != nil {
		t.Fatal(err)
	}
	repo := postgres.New(db)
	validator := validate.New(1<<20, validate.NewClamAV(clam.Address(), time.Second))
	collector := collect.New(repo, registry, classify.New(), validator, store)
	issuer, err := repo.UpsertIssuer(ctx, domain.Issuer{LegalName: "Hoa Phat Group", Ticker: "HPG"})
	if err != nil {
		t.Fatal(err)
	}
	return &archiveEnvironment{db: db, issuer: issuer, store: store, collector: collector, repo: repo, clam: clam}
}

func (e *archiveEnvironment) addSource(t *testing.T, id, seed string) domain.Source {
	t.Helper()
	source, err := e.repo.UpsertSource(context.Background(), domain.Source{ID: id, IssuerID: e.issuer.ID, OwnerKind: domain.SourceIssuerIR, Name: id, SeedURL: seed, AdapterKind: domain.AdapterHTML, Cadence: "weekly", AllowedArtifactHosts: []string{"127.0.0.1"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func (e *archiveEnvironment) run(t *testing.T, source domain.Source) domain.RunSummary {
	t.Helper()
	summary, err := e.collector.Run(context.Background(), source, e.issuer, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return summary
}

type staticRenderer struct{}

func (staticRenderer) HTML(context.Context, string) (string, error) { return "", nil }
func (staticRenderer) CaptureJSON(context.Context, string, *regexp.Regexp) ([][]byte, error) {
	return nil, nil
}

type staticDisclosureBrowser struct{}

func (staticDisclosureBrowser) Search(context.Context, string, string, adapters.DateWindow, *regexp.Regexp) ([][]byte, error) {
	return nil, nil
}

var _ ir.Renderer = staticRenderer{}
var _ hose.DisclosureBrowser = staticDisclosureBrowser{}

func assertCounts(t *testing.T, db *pgxpool.Pool, expected map[string]int) {
	t.Helper()
	for table, want := range expected {
		var got int
		if err := db.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s = %d, want %d", table, got, want)
		}
	}
}
func assertRevisionChain(t *testing.T, db *pgxpool.Pool, issuerID string) {
	t.Helper()
	var count int
	if err := db.QueryRow(context.Background(), `SELECT count(*) FROM report_revisions r JOIN financial_reports f ON f.id=r.financial_report_id WHERE f.issuer_id=$1 AND r.revision_kind='correction' AND r.supersedes_revision_id IS NOT NULL`, issuerID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("correction chain count = %d, want 1", count)
	}
}

func assertLanguagesLinkedToReport(t *testing.T, db *pgxpool.Pool, issuerID string) {
	t.Helper()
	rows, err := db.Query(context.Background(), `SELECT d.language, r.revision_kind, f.issuer_id::text FROM documents d JOIN report_revisions r ON r.id=d.report_revision_id JOIN financial_reports f ON f.id=r.financial_report_id WHERE f.issuer_id=$1 ORDER BY d.language`, issuerID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var language, revision, linkedIssuer string
		if err := rows.Scan(&language, &revision, &linkedIssuer); err != nil {
			t.Fatal(err)
		}
		if linkedIssuer != issuerID {
			t.Fatalf("document linked to issuer %q", linkedIssuer)
		}
		seen[language+":"+revision] = true
	}
	if !seen["vi:original"] || !seen["bilingual:original"] || !seen["vi:correction"] {
		t.Fatalf("language/revision links = %v", seen)
	}
}
func assertAllObjectsExist(t *testing.T, db *pgxpool.Pool, store *object.Store) {
	t.Helper()
	rows, err := db.Query(context.Background(), "SELECT object_key FROM stored_objects ORDER BY object_key")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			t.Fatal(err)
		}
		if ok, err := store.Exists(context.Background(), store.VerifiedBucket(), key); err != nil || !ok {
			t.Fatalf("object %q exists=%v err=%v", key, ok, err)
		}
	}
}
