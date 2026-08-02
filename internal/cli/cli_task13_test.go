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

func TestStatusTextIncludesDeterministicFreshnessColumns(t *testing.T) {
	finished := time.Date(2026, 8, 1, 12, 34, 56, 0, time.UTC)
	attempted := time.Date(2026, 8, 2, 1, 2, 3, 0, time.UTC)
	ops := &fakeCLIOperations{status: app.Status{
		Sources: 1,
		SourceFreshness: []app.SourceFreshness{{
			ID: "hose", Name: "HOSE", Kind: domain.SourceExchange, Cadence: "daily", Enabled: true,
			LastSuccessfulFinishedAt: &finished, LastAttemptedStartedAt: &attempted,
			LastAttemptedStatus: domain.RunFailed, Due: true, Stale: true,
		}},
	}}
	root := NewRootWithApp(config.Config{}, func(context.Context, config.Config) (*app.App, func() error, error) {
		return &app.App{Operations: ops}, func() error { return nil }, nil
	})
	root.SetArgs([]string{"status"})
	var output strings.Builder
	root.SetOut(&output)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	want := "Sources\t1\nRuns\t0\nDocuments\t0\nCoverage Gaps\t0\nReview Cases\t0\nhose\tHOSE\texchange\tdaily\tenabled=true\tlast_success=2026-08-01T12:34:56Z\tlast_attempt=2026-08-02T01:02:03Z\tlast_attempt_status=failed\tdue=true\tstale=true\n"
	if output.String() != want {
		t.Fatalf("output=%q want=%q", output.String(), want)
	}
}

func TestStatusJSONIncludesEquivalentFreshnessFields(t *testing.T) {
	ops := &fakeCLIOperations{status: app.Status{SourceFreshness: []app.SourceFreshness{{
		ID: "ir", Name: "Issuer IR", Kind: domain.SourceIssuerIR, Cadence: "weekly", Enabled: false,
		Due: false, Stale: false,
	}}}}
	root := NewRootWithApp(config.Config{}, func(context.Context, config.Config) (*app.App, func() error, error) {
		return &app.App{Operations: ops}, func() error { return nil }, nil
	})
	root.SetArgs([]string{"status", "--json"})
	var output strings.Builder
	root.SetOut(&output)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	want := `{"sources":0,"runs":0,"documents":0,"coverage_gaps":0,"review_cases":0,"source_freshness":[{"id":"ir","name":"Issuer IR","kind":"issuer_ir","cadence":"weekly","enabled":false,"last_successful_finished_at":null,"last_attempted_started_at":null,"last_attempted_status":"","due":false,"stale":false}]}` + "\n"
	if output.String() != want {
		t.Fatalf("output=%q want=%q", output.String(), want)
	}
}

func TestStatusFractionalTimestampsMatchJSONPrecision(t *testing.T) {
	finished := time.Date(2026, 8, 1, 12, 34, 56, 123456789, time.UTC)
	attempted := time.Date(2026, 8, 2, 1, 2, 3, 987654321, time.UTC)
	status := app.Status{SourceFreshness: []app.SourceFreshness{{
		ID: "hose", Name: "HOSE", Kind: domain.SourceExchange, Cadence: "daily", Enabled: true,
		LastSuccessfulFinishedAt: &finished, LastAttemptedStartedAt: &attempted,
	}}}
	newRoot := func(args ...string) (*strings.Builder, error) {
		root := NewRootWithApp(config.Config{}, func(context.Context, config.Config) (*app.App, func() error, error) {
			return &app.App{Operations: &fakeCLIOperations{status: status}}, func() error { return nil }, nil
		})
		root.SetArgs(args)
		var output strings.Builder
		root.SetOut(&output)
		if err := root.Execute(); err != nil {
			return nil, err
		}
		return &output, nil
	}
	textOutput, err := newRoot("status")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(textOutput.String(), "last_success=2026-08-01T12:34:56.123456789Z\tlast_attempt=2026-08-02T01:02:03.987654321Z") {
		t.Fatalf("text=%q", textOutput.String())
	}
	jsonOutput, err := newRoot("status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(jsonOutput.String(), `"last_successful_finished_at":"2026-08-01T12:34:56.123456789Z"`) || !strings.Contains(jsonOutput.String(), `"last_attempted_started_at":"2026-08-02T01:02:03.987654321Z"`) {
		t.Fatalf("json=%q", jsonOutput.String())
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
func (f *fakeCLIOperations) IncrementalExchange(context.Context, bool) error              { return nil }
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
