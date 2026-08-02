package ir

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestResponseCaptureLifecycleWaitsForFinishedBodyAndOrdersResults(t *testing.T) {
	capture := newResponseCaptureState()
	capture.responseReceived("request-b", true)
	capture.responseReceived("request-a", true)
	capture.loadingFinished("request-b", func() ([]byte, error) { return []byte("b"), nil })
	capture.loadingFinished("request-a", func() ([]byte, error) { return []byte("a"), nil })
	if err := capture.stopAndWait(context.Background()); err != nil {
		t.Fatal(err)
	}
	bodies, err := capture.result()
	if err != nil {
		t.Fatal(err)
	}
	if string(bodies[0]) != "a" || string(bodies[1]) != "b" {
		t.Fatalf("results not deterministic: %q", bodies)
	}
}

func TestResponseCaptureLifecycleSurfacesBodyAndLoadingErrors(t *testing.T) {
	capture := newResponseCaptureState()
	capture.responseReceived("body-error", true)
	capture.responseReceived("load-error", true)
	capture.loadingFinished("body-error", func() ([]byte, error) { return nil, errors.New("body unavailable") })
	capture.loadingFailed("load-error", errors.New("connection reset"))
	if err := capture.stopAndWait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := capture.result(); err == nil || err.Error() != "body-error: body unavailable; load-error: connection reset" {
		t.Fatalf("unexpected errors: %v", err)
	}
}

func TestResponseCaptureLifecycleRejectsLateEventsAndHonorsCancellation(t *testing.T) {
	capture := newResponseCaptureState()
	capture.responseReceived("late", true)
	if err := capture.stopAndWait(context.Background()); err != nil {
		t.Fatal(err)
	}
	capture.loadingFinished("late", func() ([]byte, error) { return []byte("unexpected"), nil })
	if bodies, err := capture.result(); err == nil || len(bodies) != 0 || err.Error() != "late: response body capture did not complete" {
		t.Fatalf("late event handling failed: bodies=%q err=%v", bodies, err)
	}

	blocked := newResponseCaptureState()
	blocked.responseReceived("blocked", true)
	started := make(chan struct{})
	release := make(chan struct{})
	blocked.loadingFinished("blocked", func() ([]byte, error) { close(started); <-release; return nil, nil })
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := blocked.stopAndWait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancellation error = %v", err)
	}
	close(release)
}
