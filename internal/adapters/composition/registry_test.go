package composition

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/adapters/acb"
	"trading-analyze/internal/adapters/hdb"
	"trading-analyze/internal/adapters/hose"
	"trading-analyze/internal/adapters/ir"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
)

func TestNewRegistryResolvesHOSEDisclosureAdapter(t *testing.T) {
	registry, err := NewRegistry(Dependencies{DisclosureBrowser: browserStub{}, Fetcher: fetcherStub{}, Renderer: rendererStub{}})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		kind domain.AdapterKind
		want any
	}{
		{domain.AdapterHOSEDisclosures, (*hose.DisclosureAdapter)(nil)},
		{domain.AdapterHTML, (*ir.HTMLAdapter)(nil)},
		{domain.AdapterBrowser, (*ir.BrowserAdapter)(nil)},
		{domain.AdapterACBAPI, (*acb.Adapter)(nil)},
		{domain.AdapterHDBAPI, (*hdb.Adapter)(nil)},
	}
	for _, tt := range tests {
		adapter, err := registry.For(tt.kind)
		if err != nil || adapter == nil {
			t.Fatalf("kind=%s adapter=%T err=%v", tt.kind, adapter, err)
		}
		switch tt.kind {
		case domain.AdapterHOSEDisclosures:
			if _, ok := adapter.(*hose.DisclosureAdapter); !ok {
				t.Fatalf("adapter=%T", adapter)
			}
		case domain.AdapterHTML:
			if _, ok := adapter.(*ir.HTMLAdapter); !ok {
				t.Fatalf("adapter=%T", adapter)
			}
		case domain.AdapterBrowser:
			if _, ok := adapter.(*ir.BrowserAdapter); !ok {
				t.Fatalf("adapter=%T", adapter)
			}
		case domain.AdapterACBAPI:
			if _, ok := adapter.(*acb.Adapter); !ok {
				t.Fatalf("adapter=%T", adapter)
			}
		}
	}
	if _, err := registry.For(domain.AdapterKind("unknown")); !errors.Is(err, adapters.ErrUnknownAdapter) {
		t.Fatalf("unknown adapter error = %v", err)
	}
}

func TestNewRegistryRejectsMissingDependency(t *testing.T) {
	if _, err := NewRegistry(Dependencies{DisclosureBrowser: browserStub{}, Fetcher: fetcherStub{}}); err == nil {
		t.Fatal("registry accepted missing IR renderer")
	}
}

func TestNewRegistryRejectsTypedNilDependencies(t *testing.T) {
	var fetcher *typedNilFetcher
	var renderer *typedNilRenderer
	var browser *typedNilBrowser
	tests := []Dependencies{
		{Fetcher: fetcher, Renderer: rendererStub{}, DisclosureBrowser: browserStub{}},
		{Fetcher: fetcherStub{}, Renderer: renderer, DisclosureBrowser: browserStub{}},
		{Fetcher: fetcherStub{}, Renderer: rendererStub{}, DisclosureBrowser: browser},
	}
	for i, deps := range tests {
		if _, err := NewRegistry(deps); !errors.Is(err, ErrMissingDependency) {
			t.Errorf("case %d error = %v, want ErrMissingDependency", i, err)
		}
	}
}

func TestNewHOSERegistryRejectsTypedNilDependencies(t *testing.T) {
	var fetcher *typedNilFetcher
	var browser *typedNilBrowser
	for i, tt := range []struct {
		browser hose.DisclosureBrowser
		fetcher hose.Fetcher
	}{
		{browser: browser, fetcher: fetcherStub{}},
		{browser: browserStub{}, fetcher: fetcher},
	} {
		if _, err := NewHOSERegistry(tt.browser, tt.fetcher); !errors.Is(err, ErrMissingDependency) {
			t.Errorf("case %d error = %v, want ErrMissingDependency", i, err)
		}
	}
}

func TestNewHOSERegistryDoesNotAdvertiseUnavailableIRAdapters(t *testing.T) {
	registry, err := NewHOSERegistry(browserStub{}, fetcherStub{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registry.For(domain.AdapterHOSEDisclosures); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []domain.AdapterKind{domain.AdapterHTML, domain.AdapterBrowser} {
		if _, err := registry.For(kind); !errors.Is(err, adapters.ErrUnknownAdapter) {
			t.Fatalf("kind=%s err=%v, want unknown adapter", kind, err)
		}
	}
}

type browserStub struct{}

func (browserStub) Search(context.Context, string, string, adapters.DateWindow, *regexp.Regexp) ([][]byte, error) {
	return nil, nil
}

type fetcherStub struct{}

func (fetcherStub) Get(context.Context, string) (fetch.Response, error) {
	return fetch.Response{Body: io.NopCloser(strings.NewReader(""))}, nil
}

type rendererStub struct{}

func (rendererStub) HTML(context.Context, string) (string, error) { return "", nil }
func (rendererStub) CaptureJSON(context.Context, string, *regexp.Regexp) ([][]byte, error) {
	return nil, nil
}

type typedNilFetcher struct{}

func (*typedNilFetcher) Get(context.Context, string) (fetch.Response, error) {
	return fetch.Response{}, nil
}

type typedNilRenderer struct{}

func (*typedNilRenderer) HTML(context.Context, string) (string, error) { return "", nil }
func (*typedNilRenderer) CaptureJSON(context.Context, string, *regexp.Regexp) ([][]byte, error) {
	return nil, nil
}

type typedNilBrowser struct{}

func (*typedNilBrowser) Search(context.Context, string, string, adapters.DateWindow, *regexp.Regexp) ([][]byte, error) {
	return nil, nil
}
