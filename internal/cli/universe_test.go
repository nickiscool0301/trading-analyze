package cli

import (
	"context"
	"errors"
	"io"
	"os"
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

func TestReadUniverseInputRejectsSecondDocument(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "universe-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString("name: VN30\n---\nname: VN30\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := readUniverseInput(file.Name()); err == nil || !strings.Contains(err.Error(), "single YAML document") {
		t.Fatalf("got %v", err)
	}
}

func TestReadUniverseInputRejectsUnknownField(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "universe-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("name: VN30\nunknown: true\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := readUniverseInput(file.Name()); err == nil || !strings.Contains(err.Error(), "field unknown not found") {
		t.Fatalf("got %v", err)
	}
}

func TestUniverseSyncJoinsFactoryCloseError(t *testing.T) {
	closeErr := errors.New("close failed")
	root := NewRootWithUniverseFactory(config.Config{}, func(config.Config) (UniverseSyncService, io.Closer, error) {
		return fakeUniverseService{}, closerFunc(func() error { return closeErr }), nil
	})
	root.SetArgs([]string{"universe", "sync", "--file", "../../configs/universe/vn30-development.yaml", "--allow-noncanonical"})
	if err := root.Execute(); !errors.Is(err, closeErr) {
		t.Fatalf("got %v", err)
	}
}

func TestNewRootWiresProductionFactory(t *testing.T) {
	root := NewRoot(config.Config{})
	root.SetArgs([]string{"universe", "sync", "--file", "../../configs/universe/vn30-development.yaml", "--allow-noncanonical"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "open PostgreSQL") {
		t.Fatalf("got %v", err)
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
