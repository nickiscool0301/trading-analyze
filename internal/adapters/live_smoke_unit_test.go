package adapters_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"trading-analyze/internal/fetch"
)

func TestLiveFetchErrorOnlyAcceptsExplicitBlockedStatuses(t *testing.T) {
	for _, status := range []int{401, 403, 429} {
		if got := liveBlockedOutcome(status); got == "" {
			t.Fatalf("status %d was not classified as blocked", status)
		}
	}
	for _, status := range []int{0, 408, 500, 502, 503, 504} {
		if got := liveBlockedOutcome(status); got != "" {
			t.Fatalf("status %d was incorrectly classified as blocked: %q", status, got)
		}
	}
	if got := liveFetchErrorOutcome(fetch.ErrTransient); got == "" {
		t.Fatal("generic transient error was incorrectly accepted")
	}
	if got := liveFetchErrorOutcome(fetch.ErrRobotsDisallowed); got == "" {
		t.Fatal("robots error was incorrectly accepted")
	}
}

func TestReadLiveBodyPropagatesReadAndCloseErrors(t *testing.T) {
	readErr := errors.New("read failed")
	if _, err := readLiveBody(failingBody{readErr: readErr}); !errors.Is(err, readErr) {
		t.Fatalf("read error = %v, want %v", err, readErr)
	}
	closeErr := errors.New("close failed")
	if _, err := readLiveBody(failingBody{body: "body", closeErr: closeErr}); !errors.Is(err, closeErr) {
		t.Fatalf("close error = %v, want %v", err, closeErr)
	}
}

type failingBody struct {
	body     string
	readErr  error
	closeErr error
}

func (b failingBody) Read(p []byte) (int, error) {
	if b.readErr != nil {
		return 0, b.readErr
	}
	return strings.NewReader(b.body).Read(p)
}

func (b failingBody) Close() error { return b.closeErr }

var _ io.ReadCloser = failingBody{}
