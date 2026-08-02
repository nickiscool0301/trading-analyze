package app

import (
	"context"
	"testing"
	"time"
	"trading-analyze/internal/collect"
	"trading-analyze/internal/coverage"
)

func TestAssembleWiresConcreteOperationsAndScheduler(t *testing.T) {
	collector := &collect.Service{}
	coverageRunner := coverage.New(fakeCoverageRepository{})
	application, cleanup, err := Assemble(Services{Collector: collector, Coverage: coverageRunner, OperationsRepo: &fakeOperationsRepository{}})
	if err != nil {
		t.Fatal(err)
	}
	if application.Operations == nil || application.Scheduler == nil {
		t.Fatal("application dependencies were not wired")
	}
	if err := cleanup(); err != nil {
		t.Fatal(err)
	}
}

type fakeCoverageRepository struct{}

func (fakeCoverageRepository) ReconcileCoverage(context.Context, string, time.Time, func(coverage.SnapshotData) (coverage.Summary, []coverage.Transition, error)) (coverage.Summary, error) {
	return coverage.Summary{}, nil
}
