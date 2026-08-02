package app

import (
	"context"
	"testing"
	"time"
	"trading-analyze/internal/domain"
)

func TestSchedulerJobsInvokeMatchingOperations(t *testing.T) {
	ops := &jobOperations{}
	jobs := SchedulerJobs(ops)
	if err := jobs.DailyHOSE(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := jobs.WeeklyIssuerIR(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := jobs.WeeklyReconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ops.daily != 1 || ops.issuer != 1 || ops.reconcile != 1 {
		t.Fatalf("counts = %+v", ops)
	}
}

type jobOperations struct{ daily, issuer, reconcile int }

func (o *jobOperations) Incremental(context.Context, bool) error                      { o.daily++; return nil }
func (o *jobOperations) IncrementalExchange(context.Context, bool) error              { o.daily++; return nil }
func (o *jobOperations) IncrementalIssuerIR(context.Context, bool) error              { o.issuer++; return nil }
func (o *jobOperations) Backfill(context.Context, int, bool) error                    { return nil }
func (o *jobOperations) CollectIssuer(context.Context, string, time.Time, bool) error { return nil }
func (o *jobOperations) Status(context.Context) (Status, error)                       { return Status{}, nil }
func (o *jobOperations) ListReviews(context.Context, ReviewFilter) ([]domain.ReviewCase, error) {
	return nil, nil
}
func (o *jobOperations) ResolveReview(context.Context, string, map[string]any) error { return nil }
func (o *jobOperations) Retry(context.Context, string) error                         { return nil }
func (o *jobOperations) Reconcile(context.Context) error                             { o.reconcile++; return nil }
