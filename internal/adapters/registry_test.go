package adapters

import (
	"context"
	"errors"
	"testing"

	"trading-analyze/internal/domain"
)

type registryAdapter struct{}

func (registryAdapter) Discover(context.Context, domain.Source, domain.Issuer, DateWindow) ([]domain.Candidate, error) {
	return nil, nil
}
func (registryAdapter) Fetch(context.Context, domain.Source, domain.Candidate) (FetchedDocument, error) {
	return FetchedDocument{}, nil
}

func TestRegistryForResolvesAndRejectsUnknownKinds(t *testing.T) {
	want := registryAdapter{}
	registry := NewRegistry(map[domain.AdapterKind]SourceAdapter{domain.AdapterHTML: want})
	got, err := registry.For(domain.AdapterHTML)
	if err != nil || got == nil {
		t.Fatalf("adapter=%T err=%v", got, err)
	}
	if _, err := registry.For(domain.AdapterBrowser); !errors.Is(err, ErrUnknownAdapter) {
		t.Fatalf("unknown adapter error = %v", err)
	}
}
