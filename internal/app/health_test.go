package app

import (
	"testing"

	"trading-analyze/internal/domain"
)

func TestSourcesNeedBrowserHealthOnlyForBrowserBackedAdapters(t *testing.T) {
	if needsBrowser([]domain.Source{{AdapterKind: domain.AdapterHTML}}) {
		t.Fatal("static sources should not require browser health")
	}
	if !needsBrowser([]domain.Source{{AdapterKind: domain.AdapterBrowser}}) {
		t.Fatal("browser source should require browser health")
	}
	if !needsBrowser([]domain.Source{{AdapterKind: domain.AdapterHOSEDisclosures}}) {
		t.Fatal("HOSE source should require browser health")
	}
}
