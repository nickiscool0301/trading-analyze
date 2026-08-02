package ir

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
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
	if len(items) != 2 {
		t.Fatalf("got %d candidates: %+v", len(items), items)
	}
	if items[0].LandingURL != source.SeedURL || !strings.Contains(items[0].ArtifactURL, ".pdf?") {
		t.Fatalf("bad provenance: %+v", items[0])
	}
	if items[0].Metadata["page_sha256"] != fixtureSHA(t, "static-report-page.html") {
		t.Fatalf("missing page fingerprint: %+v", items[0].Metadata)
	}
	if items[0].PublishedAt == nil || items[0].PublishedAt.Year() != 2025 {
		t.Fatalf("missing publication date: %+v", items[0])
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
