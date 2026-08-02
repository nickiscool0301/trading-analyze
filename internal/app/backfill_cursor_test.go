package app

import (
	"context"
	"errors"
	"testing"
	"time"
	"trading-analyze/internal/adapters"
	"trading-analyze/internal/collect"
	"trading-analyze/internal/domain"
)

func TestBackfillResumesAtExactNextWindowWithoutDuplicate(t *testing.T) {
	clock := fixedClock{time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)}
	repo := &cursorOperationsRepository{fakeOperationsRepository: &fakeOperationsRepository{snapshot: domain.UniverseSnapshot{ID: "s", Canonical: true, Members: []domain.Issuer{{ID: "i", Ticker: "HPG"}}}, sources: []domain.Source{{ID: "hose", OwnerKind: domain.SourceExchange, Enabled: true}}}}
	collector := &failingCollector{failAt: 2}
	service := NewOperations(OperationsDependencies{Repository: repo, Collector: collector, Clock: clock})
	if err := service.Backfill(context.Background(), 3, false); err == nil {
		t.Fatal("first invocation succeeded despite injected failure")
	}
	if len(collector.windows) != 2 {
		t.Fatalf("first windows = %v", collector.windows)
	}
	collector.failAt = 0
	if err := service.Backfill(context.Background(), 3, false); err != nil {
		t.Fatal(err)
	}
	if len(collector.windows) != 4 {
		t.Fatalf("all windows = %v", collector.windows)
	}
	if collector.windows[1].From != collector.windows[2].From {
		t.Fatalf("resume skipped equality: %v", collector.windows)
	}
	for i := 1; i < len(collector.windows); i++ {
		if collector.windows[i].From == collector.windows[i-1].From && i != 2 {
			t.Fatalf("unexpected duplicate at %d: %v", i, collector.windows)
		}
	}
}

type cursorOperationsRepository struct {
	*fakeOperationsRepository
	cursor time.Time
}

func (r *cursorOperationsRepository) BackfillCursor(context.Context, string, string) (time.Time, error) {
	return r.cursor, nil
}
func (r *cursorOperationsRepository) SaveBackfillCursor(_ context.Context, _, _ string, next time.Time) error {
	r.cursor = next
	return nil
}

type failingCollector struct {
	calls, failAt int
	windows       []adapters.DateWindow
}

func (c *failingCollector) RunForSnapshot(_ context.Context, _ domain.UniverseSnapshot, _ domain.Source, _ domain.Issuer, window adapters.DateWindow, _ collect.RunOptions) (domain.RunSummary, error) {
	c.calls++
	c.windows = append(c.windows, window)
	if c.failAt > 0 && c.calls == c.failAt {
		return domain.RunSummary{}, errors.New("injected collection failure")
	}
	return domain.RunSummary{}, nil
}
