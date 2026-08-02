package composition

import (
	"trading-analyze/internal/adapters"
	"trading-analyze/internal/adapters/hose"
	"trading-analyze/internal/domain"
)

// NewRegistry wires production adapters without making the hose package import its consumers.
func NewRegistry(browser hose.DisclosureBrowser, fetcher hose.Fetcher) adapters.Registry {
	return adapters.NewRegistry(map[domain.AdapterKind]adapters.SourceAdapter{
		domain.AdapterHOSEDisclosures: hose.NewDisclosureAdapter(browser, fetcher),
	})
}
