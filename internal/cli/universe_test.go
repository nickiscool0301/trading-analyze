package cli

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/universe"
)

func TestUniverseSyncRefusesNonCanonicalFixtureWithoutFlag(t *testing.T) {
	called := false
	root := NewRootWithUniverseFactory(config.Config{}, func(config.Config) (UniverseSyncService, io.Closer, error) {
		called = true
		return fakeUniverseService{}, nopCloser{}, nil
	})
	root.SetArgs([]string{"universe", "sync", "--file", "../../configs/universe/vn30-development.yaml"})
	var output strings.Builder
	root.SetOut(&output)
	root.SetErr(&output)
	err := root.Execute()
	if !errors.Is(err, universe.ErrNonCanonicalInput) {
		t.Fatalf("got %v", err)
	}
	if called {
		t.Fatal("service factory called for rejected noncanonical input")
	}
}

func TestUniverseSyncClosesFactoryResources(t *testing.T) {
	closed := false
	root := NewRootWithUniverseFactory(config.Config{}, func(config.Config) (UniverseSyncService, io.Closer, error) {
		return fakeUniverseService{}, closerFunc(func() error { closed = true; return nil }), nil
	})
	root.SetArgs([]string{"universe", "sync", "--file", "../../configs/universe/vn30-development.yaml", "--allow-noncanonical"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !closed {
		t.Fatal("factory resources were not closed")
	}
}

type fakeUniverseService struct{}

func (fakeUniverseService) Sync(context.Context, universe.Input) (domain.UniverseSnapshot, error) {
	return domain.UniverseSnapshot{}, nil
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

type closerFunc func() error

func (f closerFunc) Close() error { return f() }
