package hose

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestJSONCaptureReturnsOrderedMalformedAndBodyErrors(t *testing.T) {
	capture := &jsonCapture{pending: map[string]struct{}{}, bodies: map[string][]byte{}, errors: map[string]string{}, accepting: true, done: make(chan struct{})}
	capture.received("response-b")
	capture.finished("response-b", func() ([]byte, error) { return []byte(`{"not":"json"`), nil })
	capture.received("response-a")
	capture.finished("response-a", func() ([]byte, error) { return nil, errors.New("body unavailable") })
	if err := capture.stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, err := capture.result()
	if err == nil || err.Error() != "response-a: body unavailable; response-b: malformed JSON response" {
		t.Fatalf("capture error = %v", err)
	}
}

func TestJSONCaptureRetainsOnlyValidMatchingJSONBodies(t *testing.T) {
	capture := &jsonCapture{pending: map[string]struct{}{}, bodies: map[string][]byte{}, errors: map[string]string{}, accepting: true, done: make(chan struct{})}
	capture.received("valid")
	capture.finished("valid", func() ([]byte, error) { return []byte(`{"ok":true}`), nil })
	if err := capture.stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	bodies, err := capture.result()
	if err != nil || len(bodies) != 1 || !slices.Equal(bodies[0], []byte(`{"ok":true}`)) {
		t.Fatalf("bodies=%q err=%v", bodies, err)
	}
}
