package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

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

var _ = json.Valid
var _ = errors.Is
var _ domain.ReviewCase
var _ universe.Input
