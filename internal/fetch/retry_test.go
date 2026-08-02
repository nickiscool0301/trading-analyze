package fetch

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestClassifyStatusUsesRetryableHTTPClasses(t *testing.T) {
	tests := []struct {
		name string
		code int
		want ErrorClass
	}{
		{name: "rate limited", code: http.StatusTooManyRequests, want: ErrorTransient},
		{name: "server failure", code: http.StatusBadGateway, want: ErrorTransient},
		{name: "not found", code: http.StatusNotFound, want: ErrorGone},
		{name: "gone", code: http.StatusGone, want: ErrorGone},
		{name: "forbidden", code: http.StatusForbidden, want: ErrorAccessBlocked},
		{name: "unauthorized", code: http.StatusUnauthorized, want: ErrorAccessBlocked},
		{name: "bad request", code: http.StatusBadRequest, want: ErrorPermanent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := classifyStatus(tt.code); got != tt.want {
				t.Fatalf("classifyStatus(%d) = %q, want %q", tt.code, got, tt.want)
			}
		})
	}
}

func TestParseRetryAfterAcceptsSecondsAndHTTPDate(t *testing.T) {
	now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
	if got, ok := parseRetryAfter("3", now); !ok || got != 3*time.Second {
		t.Fatalf("numeric Retry-After = %v, %v", got, ok)
	}
	if got, ok := parseRetryAfter("Sun, 02 Aug 2026 12:00:07 GMT", now); !ok || got != 7*time.Second {
		t.Fatalf("date Retry-After = %v, %v", got, ok)
	}
	if _, ok := parseRetryAfter("invalid", now); ok {
		t.Fatal("invalid Retry-After parsed successfully")
	}
}

func TestParseRetryAfterSaturatesHugeNumericValue(t *testing.T) {
	got, ok := parseRetryAfter("999999999999999999999999999999", time.Now())
	if !ok || got != maxDuration {
		t.Fatalf("huge numeric Retry-After = %v, %v; want %v, true", got, ok, maxDuration)
	}
}

func TestParseRetryAfterSaturatesFarFutureDate(t *testing.T) {
	now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
	got, ok := parseRetryAfter("Fri, 31 Dec 9999 23:59:59 GMT", now)
	if !ok || got != maxDuration {
		t.Fatalf("far-future Retry-After = %v, %v; want %v, true", got, ok, maxDuration)
	}
}

func TestTransientErrorIsTyped(t *testing.T) {
	err := newClassifiedError(ErrorTransient, errors.New("temporary"))
	if !errors.Is(err, ErrTransient) {
		t.Fatalf("errors.Is(%v, ErrTransient) = false", err)
	}
	if ClassOf(err) != ErrorTransient {
		t.Fatalf("ClassOf(%v) = %q", err, ClassOf(err))
	}
}

func TestStatusOfPreservesHTTPStatusOnClassifiedResponseError(t *testing.T) {
	err := &responseError{err: newClassifiedError(ErrorAccessBlocked, errors.New("Forbidden")), statusCode: http.StatusForbidden}
	if got, ok := StatusOf(err); !ok || got != http.StatusForbidden {
		t.Fatalf("StatusOf(%v) = %d, %v; want 403, true", err, got, ok)
	}
}
