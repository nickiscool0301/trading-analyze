package ir

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
)

func TestHTMLAdapterDiscoversOnlyReportArtifacts(t *testing.T) {
	page := fixtureServer(t, "static-report-page.html")
	defer page.Close()

	source := domain.Source{ID: "ir-hpg", SeedURL: page.URL + "/ir/index.html", AdapterKind: domain.AdapterHTML, AllowedArtifactHosts: []string{"CDN.EXAMPLE.COM."}}
	issuer := domain.Issuer{ID: "issuer-hpg", Ticker: "HPG"}
	items, err := NewHTMLAdapter(testFetcher{client: page.Client()}).Discover(context.Background(), source, issuer, adapters.DateWindow{
		From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Fatalf("got %d candidates: %+v", len(items), items)
	}
	if items[0].LandingURL != source.SeedURL || !strings.Contains(items[0].ArtifactURL, ".pdf?") {
		t.Fatalf("bad provenance: %+v", items[0])
	}
	if items[0].Metadata["page_sha256"] != fixtureSHA(t, "static-report-page.html") {
		t.Fatalf("missing page fingerprint: %+v", items[0].Metadata)
	}
	if items[0].PublishedAt != nil || items[0].Metadata["inferred_period_end"] == nil {
		t.Fatalf("publication semantics changed: %+v", items[0])
	}
}

func TestHTMLAdapterLogsSafeDiscoveryFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `<a href="/q.pdf?token=secret">BCTC Q1 2025</a>`)
	}))
	defer server.Close()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	_, err := NewHTMLAdapter(testFetcher{client: server.Client()}, logger).Discover(context.Background(), domain.Source{ID: "source-1", SeedURL: server.URL + "/ir", AdapterKind: domain.AdapterHTML}, domain.Issuer{ID: "issuer-1"}, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	text := logs.String()
	for _, field := range []string{"source_id=source-1", "issuer_id=issuer-1", "adapter_kind=html", "candidate_count=1"} {
		if !strings.Contains(text, field) {
			t.Fatalf("missing %q in %s", field, text)
		}
	}
	if strings.Contains(text, "token") || strings.Contains(text, "secret") {
		t.Fatalf("secret leaked: %s", text)
	}
}

func TestHTMLAdapterRejectsUnsafeSeedAndArtifactURLs(t *testing.T) {
	for _, seed := range []string{"ftp://example.test/ir", "https://user:pass@example.test/ir", "://bad"} {
		_, err := NewHTMLAdapter(testFetcher{client: http.DefaultClient}).Discover(context.Background(), domain.Source{SeedURL: seed}, domain.Issuer{}, adapters.DateWindow{})
		if err == nil {
			t.Fatalf("seed %q was accepted", seed)
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<a href="ftp://example.test/BCTC-2025.pdf">BCTC 2025</a><a href="https://u:p@example.test/BCTC-2025.pdf">BCTC 2025</a><a href="//example.test/BCTC-2025.pdf">BCTC 2025</a>`)
	}))
	defer server.Close()
	items, err := NewHTMLAdapter(testFetcher{client: server.Client()}).Discover(context.Background(), domain.Source{SeedURL: server.URL + "/ir"}, domain.Issuer{}, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("unsafe artifacts accepted: %+v", items)
	}
}

func TestHTMLAdapterRejectsHTTP200ChallengePage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `<html><title>Attention required</title><body>Checking your browser... captcha challenge-platform</body></html>`)
	}))
	defer server.Close()
	_, err := NewHTMLAdapter(testFetcher{client: server.Client()}).Discover(context.Background(), domain.Source{SeedURL: server.URL + "/ir"}, domain.Issuer{Ticker: "HPG"}, adapters.DateWindow{})
	if !errors.Is(err, adapters.ErrAccessBlocked) {
		t.Fatalf("error = %v, want access blocked", err)
	}
}

func TestHTMLAdapterUsesBoundedContainerTextAndFinancialTokenBoundaries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<main>Annual page context BCTC but unrelated</main><ul><li>Báo cáo tài chính quý 1 2025 <a href="/q1.pdf">Download</a></li><li>ABCTC 2025 <a href="/bad.pdf">Download</a></li></ul>`)
	}))
	defer server.Close()
	items, err := NewHTMLAdapter(testFetcher{client: server.Client()}).Discover(context.Background(), domain.Source{SeedURL: server.URL + "/ir"}, domain.Issuer{}, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].OriginalTitle != "Download" {
		t.Fatalf("container classification or title failed: %+v", items)
	}
	if items[0].Metadata["inferred_period_end"] != "2025-03-31" {
		t.Fatalf("accented quarter date was not normalized: %+v", items[0].Metadata)
	}
}

func TestHTMLAdapterMapsQuarterToPeriodEndForWindowOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<a href="/q1.pdf">BCTC Q1 2025</a><a href="/q2.pdf">BCTC Q2 2025</a><a href="/q4.pdf">BCTC Q4 2025</a>`)
	}))
	defer server.Close()
	items, err := NewHTMLAdapter(testFetcher{client: server.Client()}).Discover(context.Background(), domain.Source{SeedURL: server.URL + "/ir"}, domain.Issuer{}, adapters.DateWindow{From: time.Date(2025, 3, 31, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 3, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].PublishedAt != nil || items[0].Metadata["inferred_period_end"] != "2025-03-31" {
		t.Fatalf("quarter filtering/metadata failed: %+v", items)
	}
}

func TestHTMLAdapterFiltersDatesDeduplicatesAndOrdersDeterministically(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<a href="/z/BCTC-2025.pdf?download=1">Báo cáo tài chính 2025</a><a href="/a/bctc-2024.zip?x=1">BÁO CÁO TÀI CHÍNH 2024</a><a href="/z/BCTC-2025.pdf?download=1">BCTC 2025</a><a href="/old/BCTC-2023.pdf">BCTC 2023</a>`)
	}))
	defer server.Close()
	items, err := NewHTMLAdapter(testFetcher{client: server.Client()}).Discover(context.Background(), domain.Source{ID: "s", SeedURL: server.URL + "/ir"}, domain.Issuer{ID: "i"}, adapters.DateWindow{From: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || !strings.Contains(items[0].ArtifactURL, "/a/") || !strings.Contains(items[1].ArtifactURL, "/z/") {
		t.Fatalf("unexpected deterministic candidates: %+v", items)
	}
}

func TestHTMLAdapterFollowsBoundedSameHostNextPagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			_, _ = io.WriteString(w, `<a href="/reports/q2.pdf">BCTC Q2 2025</a>`)
			return
		}
		_, _ = io.WriteString(w, `<a rel="next" href="/ir?page=2">Next</a><a href="/reports/q1.pdf">BCTC Q1 2025</a>`)
	}))
	defer server.Close()
	items, err := NewHTMLAdapter(testFetcher{client: server.Client()}).Discover(context.Background(), domain.Source{ID: "s", SeedURL: server.URL + "/ir?page=1"}, domain.Issuer{ID: "i"}, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || !strings.Contains(items[0].ArtifactURL, "q1.pdf") || !strings.Contains(items[1].ArtifactURL, "q2.pdf") {
		t.Fatalf("paginated candidates = %+v", items)
	}
}

func TestHTMLAdapterClosesInitialPageBeforePagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			_, _ = io.WriteString(w, `<a href="/reports/q2.pdf">BCTC Q2 2025</a>`)
			return
		}
		_, _ = io.WriteString(w, `<a rel="next" href="/ir?page=2">Next</a><a href="/reports/q1.pdf">BCTC Q1 2025</a>`)
	}))
	defer server.Close()
	client := fetch.New(config.Config{CrawlerContact: "test@example.invalid", PerHostRPS: 1000, PerHostConcurrency: 1}, fetch.WithHTTPClient(server.Client()), fetch.WithRobotsDisabled(), fetch.WithMaxAttempts(1))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	items, err := NewHTMLAdapter(client).Discover(ctx, domain.Source{ID: "s", SeedURL: server.URL + "/ir?page=1"}, domain.Issuer{ID: "i"}, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("paginated candidates = %+v", items)
	}
}

func TestHTMLAdapterFollowsReportLandingPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/article":
			_, _ = io.WriteString(w, `<a href="/reports/annual.pdf">Download BCTC 2025</a>`)
		default:
			_, _ = io.WriteString(w, `<a href="/article">Báo cáo tài chính năm 2025</a>`)
		}
	}))
	defer server.Close()

	items, err := NewHTMLAdapter(testFetcher{client: server.Client()}).Discover(context.Background(), domain.Source{SeedURL: server.URL + "/ir"}, domain.Issuer{Ticker: "DGC"}, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].LandingURL != server.URL+"/article" || !strings.Contains(items[0].ArtifactURL, "/reports/annual.pdf") {
		t.Fatalf("landing-page candidate = %+v", items)
	}
}

func TestAppendUniqueURLsCanonicalizesFragments(t *testing.T) {
	queued := map[string]bool{}
	urls := appendUniqueURLs(nil, []string{"https://example.test/report#top", "https://example.test/report#files"}, queued)
	if len(urls) != 1 || urls[0] != "https://example.test/report" {
		t.Fatalf("canonical URLs = %v", urls)
	}
}

type testFetcher struct{ client *http.Client }

func (f testFetcher) Get(ctx context.Context, rawURL string) (fetch.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fetch.Response{}, err
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return fetch.Response{}, err
	}
	return fetch.Response{Body: resp.Body, StatusCode: resp.StatusCode, FinalURL: resp.Request.URL.String(), Headers: resp.Header}, nil
}

func fixtureServer(t *testing.T, name string) *httptest.Server {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "ir", name))
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
}

func fixtureSHA(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "ir", name))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

var _ = config.Config{}
