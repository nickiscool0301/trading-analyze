package composition

import (
	"errors"
	"fmt"
	"log/slog"
	"reflect"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/adapters/acb"
	"trading-analyze/internal/adapters/hdb"
	"trading-analyze/internal/adapters/hose"
	"trading-analyze/internal/adapters/ir"
	"trading-analyze/internal/domain"
)

var ErrMissingDependency = errors.New("missing adapter composition dependency")

type Dependencies struct {
	Fetcher           ir.Fetcher
	Renderer          ir.Renderer
	DisclosureBrowser hose.DisclosureBrowser
	Logger            *slog.Logger
}

// NewRegistry wires every configured adapter kind with usable dependencies.
func NewRegistry(deps Dependencies) (adapters.Registry, error) {
	for name, dependency := range map[string]any{
		"fetcher": deps.Fetcher, "renderer": deps.Renderer, "disclosure browser": deps.DisclosureBrowser,
	} {
		if isNilDependency(dependency) {
			return adapters.Registry{}, fmt.Errorf("%w: %s", ErrMissingDependency, name)
		}
	}
	return adapters.NewRegistry(map[domain.AdapterKind]adapters.SourceAdapter{
		domain.AdapterHTML:            ir.NewHTMLAdapter(deps.Fetcher, deps.Logger),
		domain.AdapterBrowser:         ir.NewBrowserAdapter(deps.Renderer, deps.Fetcher, deps.Logger),
		domain.AdapterACBAPI:          acb.NewAdapter(deps.Fetcher, deps.Logger),
		domain.AdapterHDBAPI:          hdb.NewAdapter(deps.Fetcher, deps.Logger),
		domain.AdapterHOSEDisclosures: hose.NewDisclosureAdapter(deps.DisclosureBrowser, deps.Fetcher, deps.Logger),
	}), nil
}

// NewHOSERegistry is the narrow composition for callers that only configure HOSE.
func NewHOSERegistry(browser hose.DisclosureBrowser, fetcher hose.Fetcher) (adapters.Registry, error) {
	if isNilDependency(browser) {
		return adapters.Registry{}, fmt.Errorf("%w: disclosure browser", ErrMissingDependency)
	}
	if isNilDependency(fetcher) {
		return adapters.Registry{}, fmt.Errorf("%w: fetcher", ErrMissingDependency)
	}
	return adapters.NewRegistry(map[domain.AdapterKind]adapters.SourceAdapter{
		domain.AdapterHOSEDisclosures: hose.NewDisclosureAdapter(browser, fetcher),
	}), nil
}

func isNilDependency(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
