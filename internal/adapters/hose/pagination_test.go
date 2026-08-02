package hose

import (
	"errors"
	"testing"
)

func TestTransitionDoesNotSettleWhenDOMChangesBeforeBodyCapture(t *testing.T) {
	state := newTransitionState()
	state.begin("page-1")
	state.responseReceived("response-1")
	if state.ready("page-2", false) {
		t.Fatal("DOM change settled before response body completion")
	}
	state.bodyFinished("response-1")
	if !state.ready("page-2", false) {
		t.Fatal("settled matching response did not complete transition")
	}
}

func TestTransitionLoadingFailedSettlesAndSurfacesError(t *testing.T) {
	state := newTransitionState()
	state.begin("page-1")
	state.responseReceived("response-1")
	state.loadingFailed("response-1", errors.New("connection reset"))
	if !state.ready("page-2", false) {
		t.Fatal("loading failure did not settle transition")
	}
	if err := state.error(); err == nil || err.Error() != "response-1: connection reset" {
		t.Fatalf("transition error = %v", err)
	}
}

func TestTransitionWithNoMatchingResponsesNeedsQuietPeriod(t *testing.T) {
	state := newTransitionState()
	state.begin("page-1")
	if state.ready("page-2", false) || !state.ready("page-2", true) {
		t.Fatal("zero-response transition quiet-period handling is wrong")
	}
}
