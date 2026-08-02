package composition

import (
	"trading-analyze/internal/adapters"
	"trading-analyze/internal/adapters/hose"
	"trading-analyze/internal/adapters/ir"
	"trading-analyze/internal/domain"
)

type Dependencies struct {
	Fetcher           ir.Fetcher
	Renderer          ir.Renderer
	DisclosureBrowser hose.DisclosureBrowser
}

// NewRegistry preserves the Task 10 call shape; production callers should pass
// the IR renderer as the optional third dependency.
func NewRegistry(browser hose.DisclosureBrowser, fetcher hose.Fetcher, renderer ...ir.Renderer) adapters.Registry {
	var irRenderer ir.Renderer
	if len(renderer) > 0 {
		irRenderer = renderer[0]
	}
	return NewRegistryWithDependencies(Dependencies{Fetcher: fetcher, Renderer: irRenderer, DisclosureBrowser: browser})
}

// NewRegistryWithDependencies wires every configured adapter kind explicitly.
func NewRegistryWithDependencies(deps Dependencies) adapters.Registry {
	return adapters.NewRegistry(map[domain.AdapterKind]adapters.SourceAdapter{
		domain.AdapterHTML:            ir.NewHTMLAdapter(deps.Fetcher),
		domain.AdapterBrowser:         ir.NewBrowserAdapter(deps.Renderer, deps.Fetcher),
		domain.AdapterHOSEDisclosures: hose.NewDisclosureAdapter(deps.DisclosureBrowser, deps.Fetcher),
	})
}
