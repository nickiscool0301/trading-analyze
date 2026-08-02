package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"trading-analyze/internal/domain"
)

var (
	ErrCleanRunNotRetryable  = errors.New("clean succeeded collection run is not retryable")
	ErrReviewAlreadyResolved = errors.New("review case is already resolved")
	ErrInvalidResolution     = errors.New("resolution must be one JSON object")
)

func ValidateRetry(run domain.CollectionRun) error {
	if run.Status == domain.RunSucceeded && run.Summary.Rejected == 0 && run.Summary.ReviewCases == 0 {
		return ErrCleanRunNotRetryable
	}
	if run.Status != domain.RunFailed && run.Status != domain.RunPartial {
		return fmt.Errorf("collection run %q is not failed or reviewable", run.ID)
	}
	return nil
}

func ResolveReview(review domain.ReviewCase, resolution map[string]any, now time.Time) (domain.ReviewCase, error) {
	if review.Status != domain.ReviewOpen {
		return domain.ReviewCase{}, ErrReviewAlreadyResolved
	}
	if resolution == nil {
		return domain.ReviewCase{}, ErrInvalidResolution
	}
	review.Status = domain.ReviewResolved
	review.Resolution = resolution
	review.ResolvedAt = &now
	return review, nil
}

func ValidateResolutionJSON(body []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	var value map[string]any
	if err := decoder.Decode(&value); err != nil || value == nil {
		return ErrInvalidResolution
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return ErrInvalidResolution
	}
	return nil
}
