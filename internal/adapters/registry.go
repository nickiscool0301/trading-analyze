package adapters

import (
	"errors"
	"fmt"

	"trading-analyze/internal/domain"
)

var ErrUnknownAdapter = errors.New("source adapter not found")

// Registry is the production adapter composition consumed by collection callers.
type Registry struct {
	adapters map[domain.AdapterKind]SourceAdapter
}

func NewRegistry(adapters map[domain.AdapterKind]SourceAdapter) Registry {
	copy := make(map[domain.AdapterKind]SourceAdapter, len(adapters))
	for kind, adapter := range adapters {
		copy[kind] = adapter
	}
	return Registry{adapters: copy}
}

func (r Registry) For(kind domain.AdapterKind) (SourceAdapter, error) {
	adapter, ok := r.adapters[kind]
	if !ok || adapter == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownAdapter, kind)
	}
	return adapter, nil
}
