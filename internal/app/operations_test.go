package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
)

func TestOperationsIncrementalRunsDueSourcesThroughCanonicalSnapshot(t *testing.T) {
	repo := &fakeOperationsRepository{
		snapshot: domain.UniverseSnapshot{ID: "snapshot-1", Canonical: true, EffectiveFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Members: []domain.Issuer{{ID: "issuer-1", Ticker: "HPG"}}},
		sources:  []domain.Source{{ID: "hose", OwnerKind: domain.SourceExchange, Cadence: "daily", Enabled: true}},
	}
	collector := &fakeCollector{}
	service := NewOperations(OperationsDependencies{Repository: repo, Collector: collector, Clock: fixedClock{time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)}})
	if err := service.IncrementalExchange(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if len(collector.runs) != 1 || collector.runs[0].SourceID != "hose" || collector.runs[0].IssuerID != "issuer-1" {
		t.Fatalf("runs = %#v", collector.runs)
	}
}

func TestOperationsIncrementalScopesDailyCollectionToExchangeSources(t *testing.T) {
	repo := &fakeOperationsRepository{
		snapshot: domain.UniverseSnapshot{ID: "snapshot-1", Canonical: true, Members: []domain.Issuer{{ID: "issuer-1", Ticker: "HPG"}}},
		sources: []domain.Source{
			{ID: "hose", OwnerKind: domain.SourceExchange, Cadence: "daily", Enabled: true},
			{ID: "ir", OwnerKind: domain.SourceIssuerIR, Ticker: "HPG", Cadence: "weekly", Enabled: true},
		},
	}
	collector := &fakeCollector{}
	service := NewOperations(OperationsDependencies{Repository: repo, Collector: collector, Clock: fixedClock{time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)}})
	if err := service.IncrementalExchange(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if len(collector.runs) != 1 || collector.runs[0].SourceID != "hose" {
		t.Fatalf("daily runs = %#v, want only exchange source", collector.runs)
	}
}

func TestIncrementalExchangeAttemptsRemainingIssuersAfterFailure(t *testing.T) {
	repo := &fakeOperationsRepository{
		snapshot: domain.UniverseSnapshot{ID: "snapshot-1", Canonical: true, Members: []domain.Issuer{
			{ID: "issuer-hpg", Ticker: "HPG"},
			{ID: "issuer-fpt", Ticker: "FPT"},
			{ID: "issuer-vic", Ticker: "VIC"},
		}},
		sources: []domain.Source{{ID: "hose", OwnerKind: domain.SourceExchange, Cadence: "daily", Enabled: true}},
	}
	collector := &issuerFailureCollector{failTicker: "HPG"}
	service := NewOperations(OperationsDependencies{Repository: repo, Collector: collector, Clock: fixedClock{time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)}})
	if err := service.IncrementalExchange(context.Background(), false); err == nil {
		t.Fatal("incremental succeeded despite an issuer failure")
	}
	seen := map[string]bool{}
	for _, ticker := range collector.calls {
		seen[ticker] = true
	}
	for _, ticker := range []string{"HPG", "FPT", "VIC"} {
		if !seen[ticker] {
			t.Fatalf("incremental did not attempt %s; calls=%v", ticker, collector.calls)
		}
	}
}

func TestOperationsIncrementalRefusesNoncanonicalUnlessExplicitlyAllowed(t *testing.T) {
	repo := &fakeOperationsRepository{snapshot: domain.UniverseSnapshot{ID: "snapshot-1", Canonical: false, Members: []domain.Issuer{{ID: "issuer-1", Ticker: "HPG"}}}, sources: []domain.Source{{ID: "hose", OwnerKind: domain.SourceExchange, Cadence: "daily", Enabled: true}}}
	collector := &fakeCollector{}
	service := NewOperations(OperationsDependencies{Repository: repo, Collector: collector, Clock: fixedClock{time.Now()}})
	if err := service.Incremental(context.Background(), false); !errors.Is(err, ErrNonCanonicalSnapshot) {
		t.Fatalf("err = %v", err)
	}
	if err := service.Incremental(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !collector.runs[0].AllowNoncanonical {
		t.Fatal("override was not passed to collector")
	}
}

func TestOperationsRetryCreatesNewRunFromFailedScope(t *testing.T) {
	repo := &fakeOperationsRepository{snapshot: domain.UniverseSnapshot{ID: "snapshot-1", Canonical: true, Members: []domain.Issuer{{ID: "issuer-1", Ticker: "HPG"}}}, sources: []domain.Source{{ID: "hose", OwnerKind: domain.SourceExchange, Cadence: "daily", Enabled: true}}, runs: map[string]domain.CollectionRun{"old": {ID: "old", SourceID: "hose", IssuerID: "issuer-1", Status: domain.RunFailed, WindowStart: time.Now().Add(-time.Hour), WindowEnd: time.Now()}}}
	collector := &fakeCollector{}
	service := NewOperations(OperationsDependencies{Repository: repo, Collector: collector, Clock: fixedClock{time.Now()}})
	if err := service.Retry(context.Background(), "old"); err != nil {
		t.Fatal(err)
	}
	if len(collector.runs) != 1 || collector.runs[0].RunID == "old" {
		t.Fatalf("runs = %#v", collector.runs)
	}
}

func TestCollectIssuerRunsAllMatchingSources(t *testing.T) {
	repo := &fakeOperationsRepository{
		snapshot: domain.UniverseSnapshot{ID: "snapshot-1", Canonical: true, Members: []domain.Issuer{{ID: "issuer-1", Ticker: "VJC"}}},
		sources: []domain.Source{
			{ID: "ir-vjc-audited", OwnerKind: domain.SourceIssuerIR, Ticker: "VJC", Cadence: "weekly", Enabled: true},
			{ID: "ir-vjc-quarterly", OwnerKind: domain.SourceIssuerIR, Ticker: "VJC", Cadence: "weekly", Enabled: true},
		},
	}
	collector := &fakeCollector{}
	service := NewOperations(OperationsDependencies{Repository: repo, Collector: collector, Clock: fixedClock{time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)}})
	if err := service.CollectIssuer(context.Background(), "VJC", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), true); err != nil {
		t.Fatal(err)
	}
	if len(collector.runs) != 2 || collector.runs[0].SourceID != "ir-vjc-audited" || collector.runs[1].SourceID != "ir-vjc-quarterly" {
		t.Fatalf("runs = %#v", collector.runs)
	}
}

func TestBackfillAttemptsRemainingIssuersAfterFailure(t *testing.T) {
	repo := &fakeOperationsRepository{
		snapshot: domain.UniverseSnapshot{ID: "snapshot-1", Canonical: true, Members: []domain.Issuer{
			{ID: "issuer-hpg", Ticker: "HPG"},
			{ID: "issuer-fpt", Ticker: "FPT"},
			{ID: "issuer-vic", Ticker: "VIC"},
		}},
		sources: []domain.Source{{ID: "hose", OwnerKind: domain.SourceExchange, Enabled: true}},
	}
	collector := &issuerFailureCollector{failTicker: "HPG"}
	service := NewOperations(OperationsDependencies{Repository: repo, Collector: collector, Clock: fixedClock{time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)}})
	if err := service.Backfill(context.Background(), 1, false); err == nil {
		t.Fatal("backfill succeeded despite an issuer failure")
	}
	seen := map[string]bool{}
	for _, call := range collector.calls {
		seen[call] = true
	}
	for _, ticker := range []string{"HPG", "FPT", "VIC"} {
		if !seen[ticker] {
			t.Fatalf("backfill did not attempt %s; calls=%v", ticker, collector.calls)
		}
	}
}

func TestStatusIncludesStablePerSourceFreshness(t *testing.T) {
	repo := &freshnessOperationsRepository{fakeOperationsRepository: &fakeOperationsRepository{}}
	service := NewOperations(OperationsDependencies{Repository: repo, Collector: &fakeCollector{}, Clock: fixedClock{time.Now()}})
	status, err := service.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(status.SourceFreshness) != 1 || status.SourceFreshness[0].ID != "hose" || !status.SourceFreshness[0].Due || !status.SourceFreshness[0].Stale {
		t.Fatalf("status = %+v", status)
	}
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type fakeCollector struct{ runs []collectorCall }
type collectorCall struct {
	RunID, SourceID, IssuerID string
	AllowNoncanonical         bool
}

func (f *fakeCollector) RunForSnapshot(_ context.Context, snapshot domain.UniverseSnapshot, source domain.Source, issuer domain.Issuer, window adapters.DateWindow, options RunOptions) (domain.RunSummary, error) {
	if err := requireSnapshot(snapshot, options.AllowNoncanonical); err != nil {
		return domain.RunSummary{}, err
	}
	f.runs = append(f.runs, collectorCall{RunID: "new-" + source.ID, SourceID: source.ID, IssuerID: issuer.ID, AllowNoncanonical: options.AllowNoncanonical})
	return domain.RunSummary{}, nil
}

type issuerFailureCollector struct {
	failTicker string
	calls      []string
}

func (c *issuerFailureCollector) RunForSnapshot(_ context.Context, _ domain.UniverseSnapshot, _ domain.Source, issuer domain.Issuer, _ adapters.DateWindow, _ RunOptions) (domain.RunSummary, error) {
	c.calls = append(c.calls, issuer.Ticker)
	if issuer.Ticker == c.failTicker {
		return domain.RunSummary{}, errors.New("injected issuer failure")
	}
	return domain.RunSummary{}, nil
}

type fakeOperationsRepository struct {
	snapshot domain.UniverseSnapshot
	sources  []domain.Source
	runs     map[string]domain.CollectionRun
}

type freshnessOperationsRepository struct{ *fakeOperationsRepository }

func (f *freshnessOperationsRepository) SourceFreshness(context.Context, time.Time) ([]SourceFreshness, error) {
	return []SourceFreshness{{ID: "hose", Due: true, Stale: true}}, nil
}

func (f *fakeOperationsRepository) ActiveSnapshot(context.Context, time.Time) (domain.UniverseSnapshot, error) {
	return f.snapshot, nil
}
func (f *fakeOperationsRepository) Snapshot(context.Context, string) (domain.UniverseSnapshot, error) {
	return f.snapshot, nil
}
func (f *fakeOperationsRepository) DueSources(context.Context, time.Time) ([]domain.Source, error) {
	return f.sources, nil
}
func (f *fakeOperationsRepository) AllSources(context.Context, time.Time) ([]domain.Source, error) {
	return f.sources, nil
}
func (f *fakeOperationsRepository) IssuerAt(_ context.Context, ticker string, _ time.Time) (domain.Issuer, error) {
	for _, member := range f.snapshot.Members {
		if member.Ticker == ticker || ticker == "" {
			return member, nil
		}
	}
	return domain.Issuer{}, errors.New("issuer not found")
}
func (f *fakeOperationsRepository) SourceIssuer(_ context.Context, source domain.Source, _ time.Time) (domain.Issuer, error) {
	return f.IssuerAt(context.Background(), source.Ticker, time.Now())
}
func (f *fakeOperationsRepository) IssuerByID(_ context.Context, id string) (domain.Issuer, error) {
	for _, member := range f.snapshot.Members {
		if member.ID == id {
			return member, nil
		}
	}
	return domain.Issuer{}, errors.New("issuer not found")
}
func (f *fakeOperationsRepository) LastSuccessfulRun(context.Context, string, string) (time.Time, error) {
	return time.Time{}, nil
}
func (f *fakeOperationsRepository) Run(context.Context, string) (domain.CollectionRun, error) {
	return f.runs["old"], nil
}
func (f *fakeOperationsRepository) ReviewList(context.Context, ReviewFilter) ([]domain.ReviewCase, error) {
	return nil, nil
}
func (f *fakeOperationsRepository) Resolve(context.Context, string, map[string]any, time.Time) error {
	return nil
}
func (f *fakeOperationsRepository) Status(context.Context) (Status, error) { return Status{}, nil }
func (f *fakeOperationsRepository) ReconcileOrphans(context.Context) (OrphanSummary, error) {
	return OrphanSummary{}, nil
}
func (f *fakeOperationsRepository) BackfillCursor(context.Context, string, string) (time.Time, error) {
	return time.Time{}, nil
}
func (f *fakeOperationsRepository) SaveBackfillCursor(context.Context, string, string, time.Time) error {
	return nil
}
func requireSnapshot(snapshot domain.UniverseSnapshot, allow bool) error {
	if snapshot.Canonical || allow {
		return nil
	}
	return ErrNonCanonicalSnapshot
}
