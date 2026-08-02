package adapters

import (
	"fmt"

	"trading-analyze/internal/domain"
)

// Registry is the production adapter composition consumed by collection callers.
type Registry map[domain.AdapterKind]SourceAdapter

func (r Registry) For(kind domain.AdapterKind) (SourceAdapter, error) {
	adapter, ok := r[kind]
	if !ok || adapter == nil {
		return nil, fmt.Errorf("source adapter not found: %s", kind)
	}
	return adapter, nil
}
