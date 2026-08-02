package app

import (
	"errors"
	"testing"
	"time"

	"trading-analyze/internal/domain"
)

func TestRetryRejectsCleanSucceededRun(t *testing.T) {
	err := ValidateRetry(domain.CollectionRun{Status: domain.RunSucceeded, Summary: domain.RunSummary{Verified: 1}})
	if !errors.Is(err, ErrCleanRunNotRetryable) {
		t.Fatalf("err = %v", err)
	}
}

func TestRetryAllowsFailedOrReviewableRun(t *testing.T) {
	for _, status := range []domain.RunStatus{domain.RunFailed, domain.RunPartial} {
		if err := ValidateRetry(domain.CollectionRun{Status: status}); err != nil {
			t.Fatalf("%s: %v", status, err)
		}
	}
}

func TestReviewResolutionRequiresOpenCaseAndAddsAuditTime(t *testing.T) {
	now := time.Date(2026, 8, 2, 1, 0, 0, 0, time.UTC)
	resolved, err := ResolveReview(domain.ReviewCase{ID: "review-1", Status: domain.ReviewOpen}, map[string]any{"decision": "accept"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != domain.ReviewResolved || resolved.ResolvedAt == nil || resolved.Resolution["decision"] != "accept" {
		t.Fatalf("resolved = %#v", resolved)
	}
	if err := ValidateResolutionJSON([]byte(`{"decision":"accept"} {}`)); err == nil {
		t.Fatal("accepted multiple JSON values")
	}
}
