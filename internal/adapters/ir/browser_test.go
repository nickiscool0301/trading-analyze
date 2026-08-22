package ir

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
)

func TestBrowserAdapterUsesRenderedDOM(t *testing.T) {
	renderer := rendererStub{html: `<a href="/reports/BCTC-Q1-2025.pdf?download=1">BCTC hop nhat Q1 2025</a>`}
	adapter := NewBrowserAdapter(&renderer, testFetcher{})
	items, err := adapter.Discover(context.Background(), domain.Source{ID: "ir-fpt", SeedURL: "https://fpt.example/ir", AdapterKind: domain.AdapterBrowser}, domain.Issuer{ID: "issuer-fpt", Ticker: "FPT"}, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || !strings.HasSuffix(items[0].ArtifactURL, ".pdf?download=1") {
		t.Fatalf("got %+v", items)
	}
	if renderer.gotURL != "https://fpt.example/ir" || items[0].Metadata["page_sha256"] == "" {
		t.Fatalf("renderer URL = %q", renderer.gotURL)
	}
}

func TestBrowserAdapterRejectsUnsafeSeedBeforeRendering(t *testing.T) {
	renderer := rendererStub{}
	_, err := NewBrowserAdapter(&renderer, testFetcher{}).Discover(context.Background(), domain.Source{SeedURL: "https://user:pass@example.test/ir"}, domain.Issuer{}, adapters.DateWindow{})
	if err == nil {
		t.Fatal("unsafe browser seed accepted")
	}
	if renderer.gotURL != "" {
		t.Fatalf("renderer was called for unsafe URL: %q", renderer.gotURL)
	}
}

func TestBrowserAdapterRejectsHTTP200ChallengePage(t *testing.T) {
	renderer := rendererStub{html: `<html><body>captcha challenge-platform</body></html>`}
	_, err := NewBrowserAdapter(&renderer, testFetcher{}).Discover(context.Background(), domain.Source{SeedURL: "https://fpt.example/ir", AdapterKind: domain.AdapterBrowser}, domain.Issuer{Ticker: "FPT"}, adapters.DateWindow{})
	if !errors.Is(err, adapters.ErrAccessBlocked) {
		t.Fatalf("error = %v, want access blocked", err)
	}
}

func TestBrowserAdapterFollowsRenderedPagination(t *testing.T) {
	renderer := &paginationRenderer{pages: map[string]string{
		"https://fpt.example/ir?page=1": `<a rel="next" href="/ir?page=2">Next</a><a href="/reports/q1.pdf">BCTC Q1 2025</a>`,
		"https://fpt.example/ir?page=2": `<a href="/reports/q2.pdf">BCTC Q2 2025</a>`,
	}}
	items, err := NewBrowserAdapter(renderer, testFetcher{}).Discover(context.Background(), domain.Source{ID: "ir-fpt", SeedURL: "https://fpt.example/ir?page=1", AdapterKind: domain.AdapterBrowser}, domain.Issuer{ID: "issuer-fpt", Ticker: "FPT"}, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || !strings.Contains(items[0].ArtifactURL, "q1.pdf") || !strings.Contains(items[1].ArtifactURL, "q2.pdf") {
		t.Fatalf("paginated candidates = %+v", items)
	}
}

func TestBrowserAdapterUsesPaginationPageAsArtifactBase(t *testing.T) {
	renderer := &paginationRenderer{pages: map[string]string{
		"https://fpt.example/ir?page=1":      `<a rel="next" href="/archive/page-2">Next</a>`,
		"https://fpt.example/archive/page-2": `<a href="reports/BCTC-Q2-2025.pdf">BCTC Q2 2025</a>`,
	}}
	items, err := NewBrowserAdapter(renderer, testFetcher{}).Discover(context.Background(), domain.Source{SeedURL: "https://fpt.example/ir?page=1"}, domain.Issuer{Ticker: "FPT"}, adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ArtifactURL != "https://fpt.example/archive/reports/BCTC-Q2-2025.pdf" || items[0].LandingURL != "https://fpt.example/archive/page-2" {
		t.Fatalf("pagination provenance = %+v", items)
	}
}

type rendererStub struct{ html, gotURL string }

func (r *rendererStub) HTML(_ context.Context, rawURL string) (string, error) {
	r.gotURL = rawURL
	return r.html, nil
}
func (r *rendererStub) CaptureJSON(context.Context, string, *regexp.Regexp) ([][]byte, error) {
	return nil, nil
}

type paginationRenderer struct{ pages map[string]string }

func (r *paginationRenderer) HTML(_ context.Context, rawURL string) (string, error) {
	return r.pages[rawURL], nil
}

func (r *paginationRenderer) CaptureJSON(context.Context, string, *regexp.Regexp) ([][]byte, error) {
	return nil, nil
}

var _ io.ReadCloser = http.NoBody
var _ = fetch.Response{}
