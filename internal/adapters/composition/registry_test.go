package composition

import (
	"context"
	"io"
	"regexp"
	"strings"
	"testing"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/adapters/hose"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
)

func TestNewRegistryResolvesHOSEDisclosureAdapter(t *testing.T) {
	registry := NewRegistry(browserStub{}, fetcherStub{})
	adapter, err := registry.For(domain.AdapterHOSEDisclosures)
	if err != nil || adapter == nil {
		t.Fatalf("adapter=%T err=%v", adapter, err)
	}
	if _, ok := adapter.(*hose.DisclosureAdapter); !ok {
		t.Fatalf("adapter=%T", adapter)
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
