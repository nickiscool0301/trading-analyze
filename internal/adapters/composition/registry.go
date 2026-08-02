package composition

import (
	"errors"
	"fmt"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/adapters/hose"
	"trading-analyze/internal/adapters/ir"
	"trading-analyze/internal/domain"
)

var ErrMissingDependency = errors.New("missing adapter composition dependency")

type Dependencies struct {
	Fetcher           ir.Fetcher
	Renderer          ir.Renderer
	DisclosureBrowser hose.DisclosureBrowser
}

// NewRegistry wires every configured adapter kind with usable dependencies.
func NewRegistry(deps Dependencies) (adapters.Registry, error) {
	if deps.Fetcher == nil {
		return adapters.Registry{}, fmt.Errorf("%w: fetcher", ErrMissingDependency)
	}
	if deps.Renderer == nil {
		return adapters.Registry{}, fmt.Errorf("%w: renderer", ErrMissingDependency)
	}
	if deps.DisclosureBrowser == nil {
		return adapters.Registry{}, fmt.Errorf("%w: disclosure browser", ErrMissingDependency)
	}
	return adapters.NewRegistry(map[domain.AdapterKind]adapters.SourceAdapter{
		domain.AdapterHTML:            ir.NewHTMLAdapter(deps.Fetcher),
		domain.AdapterBrowser:         ir.NewBrowserAdapter(deps.Renderer, deps.Fetcher),
		domain.AdapterHOSEDisclosures: hose.NewDisclosureAdapter(deps.DisclosureBrowser, deps.Fetcher),
	}), nil
}

// NewHOSERegistry is the narrow composition for callers that only configure HOSE.
func NewHOSERegistry(browser hose.DisclosureBrowser, fetcher hose.Fetcher) adapters.Registry {
	return adapters.NewRegistry(map[domain.AdapterKind]adapters.SourceAdapter{
		domain.AdapterHOSEDisclosures: hose.NewDisclosureAdapter(browser, fetcher),
	})
}
