package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/app"
	"trading-analyze/internal/collect"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/store/object"
	"trading-analyze/internal/store/postgres"
	"trading-analyze/internal/testutil"
	"trading-analyze/internal/validate"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
)

func TestArchiveEndToEndIsIdempotentAndAuditable(t *testing.T) {
	source := StartFirstPartyFixtureServer(t, []FixturePublication{
		{Title: "BCTC hop nhat Quy 1 nam 2025", Path: "/hpg-q1-2025-vi.pdf", Bytes: []byte("%PDF-1.7 q1 vi")},
		{Title: "BCTC hop nhat Quy 1 nam 2025 English", Path: "/hpg-q1-2025-en.pdf", Bytes: []byte("%PDF-1.7 q1 en")},
		{Title: "Dinh chinh BCTC hop nhat Quy 1 nam 2025", Path: "/hpg-q1-2025-correction.pdf", Bytes: []byte("%PDF-1.7 q1 corrected")},
	})
	env := startArchiveEnvironment(t, source)
	if err := env.app.Operations.CollectIssuer(context.Background(), "HPG", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), false); err != nil {
		t.Fatal(err)
	}
	if err := env.app.Operations.Backfill(context.Background(), 2, false); err != nil {
		t.Fatal(err)
	}
	assertCounts(t, env.db, map[string]int{"financial_reports": 1, "report_revisions": 2, "stored_objects": 3, "documents": 3, "publications": 6})
	assertLanguagesLinkedToReport(t, env.db, env.issuer.ID)
	assertRevisionChain(t, env.db, env.issuer.ID)
	assertAllObjectsExist(t, env.db, env.store)
	assertCrossSourceObjectDeduplication(t, env.db, env.issuer.ID)
	if err := env.app.Operations.CollectIssuer(context.Background(), "HPG", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), false); err != nil {
		t.Fatal(err)
	}
	assertCounts(t, env.db, map[string]int{"stored_objects": 3, "documents": 3, "publications": 6})
}

func TestEnglishOnlyReportCreatesMissingVietnameseGap(t *testing.T) {
	fixture := StartFirstPartyFixtureServer(t, []FixturePublication{{Title: "Consolidated financial statements annual 2025 audited", Path: "/annual.pdf", Bytes: []byte("%PDF-1.7 annual english")}})
	env := startArchiveEnvironment(t, fixture)
	if err := env.app.Operations.CollectIssuer(context.Background(), "HPG", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), false); err != nil {
		t.Fatal(err)
	}
	if err := env.app.Operations.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertCoverageReason(t, env.db, domain.GapMissingVietnameseDocument)
}

func TestInvalidHTMLCreatesNoDocumentAndReviewCase(t *testing.T) {
	fixture := StartFirstPartyFixtureServer(t, []FixturePublication{{Title: "BCTC hop nhat Quy 1 nam 2025", Path: "/invalid.pdf", Bytes: []byte("<html>not a PDF</html>")}})
	env := startArchiveEnvironment(t, fixture)
	if err := env.app.Operations.CollectIssuer(context.Background(), "HPG", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), false); err != nil {
		t.Fatal(err)
	}
	assertCounts(t, env.db, map[string]int{"documents": 0, "review_cases": 1})
	assertReviewKind(t, env.db, domain.ReviewInvalidDocument, 1)
}

func TestBlockedArtifactCreatesExactlyOneSourceReviewCase(t *testing.T) {
	fixture := StartFirstPartyFixtureServer(t, []FixturePublication{{Title: "BCTC hop nhat Quy 1 nam 2025", Path: "/blocked.pdf", StatusCode: 403, Bytes: []byte("blocked")}})
	env := startArchiveEnvironment(t, fixture)
	if err := env.app.Operations.CollectIssuer(context.Background(), "HPG", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), false); err != nil {
		t.Fatal(err)
	}
	assertReviewKind(t, env.db, domain.ReviewAccessBlocked, 1)
	assertCounts(t, env.db, map[string]int{"review_cases": 1, "documents": 0})
}

func TestNoncanonicalSnapshotBlocksCollectionWithoutOverride(t *testing.T) {
	fixture := StartFirstPartyFixtureServer(t, []FixturePublication{{Title: "BCTC hop nhat Quy 1 nam 2025", Path: "/report.pdf", Bytes: []byte("%PDF-1.7 report")}})
	env := startArchiveEnvironmentWithCanonical(t, fixture, false)
	err := env.app.Operations.CollectIssuer(context.Background(), "HPG", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), false)
	if !errors.Is(err, app.ErrNonCanonicalSnapshot) {
		t.Fatalf("error = %v", err)
	}
}

func TestQ4AndAuditedAnnualRemainSeparateReports(t *testing.T) {
	fixture := StartFirstPartyFixtureServer(t, []FixturePublication{
		{Title: "BCTC hop nhat Quy 4 nam 2025", Path: "/q4.pdf", Bytes: []byte("%PDF-1.7 q4")},
		{Title: "Bao cao tai chinh hop nhat nam 2025 da kiem toan", Path: "/annual.pdf", Bytes: []byte("%PDF-1.7 annual")},
	})
	env := startArchiveEnvironment(t, fixture)
	if err := env.app.Operations.CollectIssuer(context.Background(), "HPG", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), false); err != nil {
		t.Fatal(err)
	}
	assertCounts(t, env.db, map[string]int{"financial_reports": 2})
}

func TestReconcileDetectsOrphanWithoutDeletingImmutableObject(t *testing.T) {
	fixture := StartFirstPartyFixtureServer(t, nil)
	env := startArchiveEnvironment(t, fixture)
	payload := []byte("%PDF-1.7 orphan")
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])
	if _, err := env.store.PutVerified(context.Background(), validate.Result{SHA256: sha, MediaType: "application/pdf", ByteLength: int64(len(payload)), Bytes: payload}); err != nil {
		t.Fatal(err)
	}
	if err := env.app.Operations.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertReviewKind(t, env.db, domain.ReviewInvalidDocument, 1)
	var storedSHA, mediaType, objectKey, scanStatus string
	var byteLength int64
	if err := env.db.QueryRow(context.Background(), "SELECT sha256, media_type, byte_length, object_key, scan_status FROM stored_objects").Scan(&storedSHA, &mediaType, &byteLength, &objectKey, &scanStatus); err != nil {
		t.Fatal(err)
	}
	if storedSHA != sha || mediaType != "application/pdf" || byteLength != int64(len(payload)) || objectKey != object.VerifiedKey(sha) || scanStatus != "clean" {
		t.Fatalf("adopted metadata = sha=%s media=%s size=%d key=%s status=%s", storedSHA, mediaType, byteLength, objectKey, scanStatus)
	}
	if err := env.app.Operations.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertCounts(t, env.db, map[string]int{"stored_objects": 1, "review_cases": 1})
	if ok, err := env.store.Exists(context.Background(), env.store.VerifiedBucket(), object.VerifiedKey(sha)); err != nil || !ok {
		t.Fatalf("orphan object exists=%v err=%v", ok, err)
	}
}

func TestReconcileRejectsTamperedVerifiedObjectAndIsIdempotent(t *testing.T) {
	fixture := StartFirstPartyFixtureServer(t, nil)
	env := startArchiveEnvironment(t, fixture)
	expected := []byte("expected bytes")
	tampered := []byte("tampered bytes")
	sum := sha256.Sum256(expected)
	sha := hex.EncodeToString(sum[:])
	key := object.VerifiedKey(sha)
	if _, err := env.client.PutObject(context.Background(), env.store.VerifiedBucket(), key, bytes.NewReader(tampered), int64(len(tampered)), minio.PutObjectOptions{ContentType: "application/pdf"}); err != nil {
		t.Fatal(err)
	}
	if err := env.app.Operations.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertCounts(t, env.db, map[string]int{"stored_objects": 0, "review_cases": 1})
	var expectedSHA, actualSHA string
	if err := env.db.QueryRow(context.Background(), "SELECT details->>'expected_sha256', details->>'actual_sha256' FROM review_cases WHERE kind=$1", domain.ReviewInvalidDocument).Scan(&expectedSHA, &actualSHA); err != nil {
		t.Fatal(err)
	}
	if expectedSHA != sha || actualSHA == sha || actualSHA == "" {
		t.Fatalf("mismatch review expected=%s actual=%s", expectedSHA, actualSHA)
	}
	if err := env.app.Operations.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertCounts(t, env.db, map[string]int{"stored_objects": 0, "review_cases": 1})
	if ok, err := env.store.Exists(context.Background(), env.store.VerifiedBucket(), key); err != nil || !ok {
		t.Fatalf("tampered object exists=%v err=%v", ok, err)
	}
}

func TestBackfillCursorResumesNextUnfinishedWindow(t *testing.T) {
	fixture := StartFirstPartyFixtureServer(t, []FixturePublication{{Title: "BCTC hop nhat Quy 1 nam 2025", Path: "/report.pdf", Bytes: []byte("%PDF-1.7 report")}})
	env := startArchiveEnvironment(t, fixture)
	windows := collect.BackfillWindows(time.Now().UTC(), 2)
	if err := env.repo.SaveBackfillCursor(context.Background(), "fixture-hose", env.issuer.ID, windows[1].From); err != nil {
		t.Fatal(err)
	}
	if err := env.app.Operations.Backfill(context.Background(), 2, false); err != nil {
		t.Fatal(err)
	}
	var runs int
	if err := env.db.QueryRow(context.Background(), "SELECT count(*) FROM collection_runs WHERE source_id='fixture-hose' AND issuer_id=$1", env.issuer.ID).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if runs != 1 {
		t.Fatalf("HOSE runs = %d, want one resumed window", runs)
	}
}

type archiveEnvironment struct {
	db     *pgxpool.Pool
	client *minio.Client
	issuer domain.Issuer
	store  *object.Store
	app    *app.App
	repo   *postgres.Repository
}

func startArchiveEnvironment(t *testing.T, fixture FixtureSource) *archiveEnvironment {
	return startArchiveEnvironmentWithCanonical(t, fixture, true)
}

func startArchiveEnvironmentWithCanonical(t *testing.T, fixture FixtureSource, canonical bool) *archiveEnvironment {
	t.Helper()
	db := testutil.NewPostgres(t)
	t.Cleanup(db.Close)
	ctx := context.Background()
	if err := postgres.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	minioCfg, client := testutil.NewMinIOWithConfig(t)
	nameHash := sha256.Sum256([]byte(t.Name()))
	suffix := hex.EncodeToString(nameHash[:])[:16]
	clam := testutil.NewClamAV(t)
	repo := postgres.New(db)
	issuer, err := repo.UpsertIssuer(ctx, domain.Issuer{LegalName: "Hoa Phat Group"})
	if err != nil {
		t.Fatal(err)
	}
	minioCfg.DatabaseURL = db.Config().ConnString()
	minioCfg.CrawlerContact = "integration@example.invalid"
	minioCfg.PerHostRPS, minioCfg.PerHostConcurrency = 1, 1
	minioCfg.MaxDocumentBytes = 1 << 20
	minioCfg.VerifiedBucket, minioCfg.QuarantineBucket = "verified-"+suffix, "quarantine-"+suffix
	minioCfg.ClamAVAddress = clam.Address()
	sources := []domain.Source{
		{ID: "fixture-ir", IssuerID: issuer.ID, Ticker: "HPG", OwnerKind: domain.SourceIssuerIR, Name: "Fixture issuer IR", SeedURL: fixture.Server.URL + "/reports", AdapterKind: domain.AdapterHTML, Cadence: "weekly", AllowedArtifactHosts: []string{"127.0.0.1"}, Enabled: true},
		{ID: "fixture-hose", OwnerKind: domain.SourceExchange, Name: "Fixture HOSE", SeedURL: fixture.Server.URL + "/hose", AdapterKind: domain.AdapterHOSEDisclosures, Cadence: "daily", AllowedArtifactHosts: []string{"127.0.0.1"}, Enabled: true},
	}
	fetcher := fetch.New(minioCfg, fetch.WithHTTPClient(http.DefaultClient))
	application, closeApp, err := app.BuildWithDependencies(ctx, minioCfg, app.BuildDependencies{
		Fetcher: fetcher, BrowserHealth: func(context.Context) error { return nil },
		LoadSources:       func(string) ([]domain.Source, error) { return sources, nil },
		DisclosureBrowser: fixtureDisclosureBrowser{Publications: fixture.Publications},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := closeApp(); err != nil {
			t.Errorf("close app: %v", err)
		}
	})
	member := issuer
	member.Ticker = "HPG"
	if _, err := repo.CreateUniverseSnapshot(ctx, domain.UniverseSnapshot{Name: "VN30", AnnouncedAt: time.Date(2024, 12, 15, 0, 0, 0, 0, time.UTC), EffectiveFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), EvidenceURL: "https://hose.example/evidence.pdf", EvidenceSHA256: strings.Repeat("a", 64), Canonical: canonical, Members: []domain.Issuer{member}}); err != nil {
		t.Fatal(err)
	}
	store, err := object.NewWithClient(ctx, client, minioCfg.VerifiedBucket, minioCfg.QuarantineBucket)
	if err != nil {
		t.Fatal(err)
	}
	return &archiveEnvironment{db: db, client: client, issuer: issuer, store: store, app: application, repo: repo}
}

func assertReviewKind(t *testing.T, db *pgxpool.Pool, kind domain.ReviewKind, want int) {
	t.Helper()
	var got int
	if err := db.QueryRow(context.Background(), "SELECT count(*) FROM review_cases WHERE kind=$1", kind).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("review kind %q count = %d, want %d", kind, got, want)
	}
}

func assertCoverageReason(t *testing.T, db *pgxpool.Pool, reason domain.GapReason) {
	t.Helper()
	var got int
	if err := db.QueryRow(context.Background(), "SELECT count(*) FROM coverage_gaps WHERE reason=$1", reason).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got == 0 {
		t.Fatalf("coverage reason %q not found", reason)
	}
}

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

func assertCrossSourceObjectDeduplication(t *testing.T, db *pgxpool.Pool, issuerID string) {
	t.Helper()
	rows, err := db.Query(context.Background(), `SELECT so.sha256, count(DISTINCT d.id), count(DISTINCT d.report_revision_id), count(DISTINCT p.source_id), array_agg(DISTINCT p.source_id ORDER BY p.source_id) FROM stored_objects so JOIN documents d ON d.object_sha256=so.sha256 JOIN publications p ON p.document_id=d.id JOIN report_revisions r ON r.id=d.report_revision_id JOIN financial_reports f ON f.id=r.financial_report_id WHERE f.issuer_id=$1 GROUP BY so.sha256 ORDER BY so.sha256`, issuerID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var sha string
		var documents, revisions, sources int
		var sourceIDs []string
		if err := rows.Scan(&sha, &documents, &revisions, &sources, &sourceIDs); err != nil {
			t.Fatal(err)
		}
		if sources != 2 || !strings.EqualFold(strings.Join(sourceIDs, ","), "fixture-hose,fixture-ir") {
			t.Fatalf("SHA %s source publications = %v", sha, sourceIDs)
		}
		if documents != 1 || revisions != 1 {
			t.Fatalf("SHA %s linkage documents=%d revisions=%d", sha, documents, revisions)
		}
		found = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("no cross-source SHA/document/revision linkage found")
	}
}
