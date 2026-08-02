package ir

import (
	"context"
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

type rendererStub struct{ html, gotURL string }

func (r *rendererStub) HTML(_ context.Context, rawURL string) (string, error) {
	r.gotURL = rawURL
	return r.html, nil
}
func (r *rendererStub) CaptureJSON(context.Context, string, *regexp.Regexp) ([][]byte, error) {
	return nil, nil
}

var _ io.ReadCloser = http.NoBody
var _ = fetch.Response{}
