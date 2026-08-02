package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/app"
	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/universe"
)

func TestRootContainsTask13Commands(t *testing.T) {
	root := NewRootWithApp(config.Config{}, func(context.Context, config.Config) (*app.App, func() error, error) {
		return testApp(), func() error { return nil }, nil
	})
	for _, path := range []string{
		"universe sync", "collect incremental", "collect backfill", "collect issuer",
		"status", "review list", "review resolve", "retry", "reconcile", "schedule",
	} {
		if _, _, err := root.Find(strings.Fields(path)); err != nil {
			t.Errorf("missing %q: %v", path, err)
		}
	}
}

func TestReviewResolveRejectsNonSingleJSONValue(t *testing.T) {
	file := writeTemp(t, "{} {}")
	root := NewRootWithApp(config.Config{}, func(context.Context, config.Config) (*app.App, func() error, error) {
		return testApp(), func() error { return nil }, nil
	})
	root.SetArgs([]string{"review", "resolve", "--id", "review-1", "--resolution", file})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "single JSON value") {
		t.Fatalf("error = %v", err)
	}
}

func TestReviewResolveRejectsOversizedJSON(t *testing.T) {
	file := writeTemp(t, strings.Repeat("x", maxResolutionBytes+1))
	root := NewRootWithApp(config.Config{}, func(context.Context, config.Config) (*app.App, func() error, error) {
		return testApp(), func() error { return nil }, nil
	})
	root.SetArgs([]string{"review", "resolve", "--id", "review-1", "--resolution", file})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "maximum size") {
		t.Fatalf("error = %v", err)
	}
}

func TestStatusCommandInvokesInjectedOperation(t *testing.T) {
	ops := &fakeCLIOperations{status: app.Status{Sources: 2}}
	root := NewRootWithApp(config.Config{}, func(context.Context, config.Config) (*app.App, func() error, error) {
		return &app.App{Operations: ops}, func() error { return nil }, nil
	})
	root.SetArgs([]string{"status", "--json"})
	var output strings.Builder
	root.SetOut(&output)
	root.SetErr(&output)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !ops.statusCalled || !strings.Contains(output.String(), `"sources":2`) {
		t.Fatalf("called=%v output=%s", ops.statusCalled, output.String())
	}
}

func TestReviewListPassesSourceAndTickerFilters(t *testing.T) {
	ops := &fakeCLIOperations{}
	root := NewRootWithApp(config.Config{}, func(context.Context, config.Config) (*app.App, func() error, error) {
		return &app.App{Operations: ops}, func() error { return nil }, nil
	})
	root.SetArgs([]string{"review", "list", "--source", "hose", "--ticker", "HPG"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if ops.filter.SourceID != "hose" || ops.filter.Ticker != "HPG" {
		t.Fatalf("filter=%+v", ops.filter)
	}
}

func writeTemp(t *testing.T, contents string) string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "resolution-*.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(file, contents); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Name()
}

func testApp() *app.App {
	return &app.App{}
}

type fakeCLIOperations struct {
	status       app.Status
	statusCalled bool
	filter       app.ReviewFilter
}

func (f *fakeCLIOperations) Incremental(context.Context, bool) error                      { return nil }
func (f *fakeCLIOperations) IncrementalIssuerIR(context.Context, bool) error              { return nil }
func (f *fakeCLIOperations) Backfill(context.Context, int, bool) error                    { return nil }
func (f *fakeCLIOperations) CollectIssuer(context.Context, string, time.Time, bool) error { return nil }
func (f *fakeCLIOperations) Status(context.Context) (app.Status, error) {
	f.statusCalled = true
	return f.status, nil
}
func (f *fakeCLIOperations) ListReviews(_ context.Context, filter app.ReviewFilter) ([]domain.ReviewCase, error) {
	f.filter = filter
	return nil, nil
}
func (f *fakeCLIOperations) ResolveReview(context.Context, string, map[string]any) error { return nil }
func (f *fakeCLIOperations) Retry(context.Context, string) error                         { return nil }
func (f *fakeCLIOperations) Reconcile(context.Context) error                             { return nil }

var _ = json.Valid
var _ = errors.Is
var _ domain.ReviewCase
var _ universe.Input
