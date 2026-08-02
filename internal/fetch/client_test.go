package fetch

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"trading-analyze/internal/config"
)

func TestClientRetriesTemporaryServerFailure(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "temporary", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = io.WriteString(w, "%PDF-1.7 report")
	}))
	defer server.Close()
	client := newTestClient(server.Client(), WithRobotsDisabled(), WithMaxAttempts(2), WithBackoff(time.Millisecond), WithJitter(func(time.Duration) time.Duration { return 0 }))
	response, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if calls.Load() != 2 {
		t.Fatalf("calls = %d", calls.Load())
	}
}

func TestClientDoesNotRetryForbidden(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer server.Close()
	_, err := newTestClient(server.Client(), WithRobotsDisabled(), WithMaxAttempts(4)).Get(context.Background(), server.URL)
	if !errors.Is(err, ErrAccessBlocked) {
		t.Fatalf("got %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d", calls.Load())
	}
}

func TestClientHonorsConditionalHeadersAndNotModified(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("If-None-Match") != `"abc"` || r.Header.Get("If-Modified-Since") != "Mon, 01 Jan 2024 00:00:00 GMT" {
			t.Fatalf("conditional headers missing: %v", r.Header)
		}
		w.Header().Set("ETag", `"abc"`)
		w.WriteHeader(http.StatusNotModified)
	}))
	defer server.Close()
	response, err := newTestClient(server.Client()).GetConditional(context.Background(), Request{URL: server.URL, ETag: `"abc"`, ModifiedSince: "Mon, 01 Jan 2024 00:00:00 GMT"})
	if err != nil {
		t.Fatal(err)
	}
	if !response.NotModified || response.StatusCode != http.StatusNotModified {
		t.Fatalf("response = %+v", response)
	}
	if response.Body != nil {
		response.Body.Close()
	}
}

func TestClientHonorsRetryAfterWithoutRealSleep(t *testing.T) {
	var calls atomic.Int32
	var delays []time.Duration
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	client := newTestClient(server.Client(), WithRobotsDisabled(), WithMaxAttempts(2), WithBackoff(time.Millisecond), WithJitter(func(time.Duration) time.Duration { return 0 }), WithSleep(func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}))
	response, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if len(delays) != 1 || delays[0] != 2*time.Second {
		t.Fatalf("retry delays = %v", delays)
	}
}

func TestClientUsesInjectedClockForRetryAfterDate(t *testing.T) {
	var calls atomic.Int32
	var delays []time.Duration
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "Sun, 02 Aug 2026 12:00:07 GMT")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	client := newTestClient(server.Client(), WithRobotsDisabled(), WithNow(func() time.Time { return time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC) }), WithMaxAttempts(2), WithBackoff(time.Millisecond), WithJitter(func(time.Duration) time.Duration { return 0 }), WithSleep(func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}))
	response, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if len(delays) != 1 || delays[0] != 7*time.Second {
		t.Fatalf("retry delays = %v", delays)
	}
}

func TestClientStopsRetryPromptlyWhenContextIsCanceled(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	client := newTestClient(server.Client(), WithRobotsDisabled(), WithMaxAttempts(3), WithBackoff(time.Hour), WithJitter(func(time.Duration) time.Duration { return 0 }))
	done := make(chan error, 1)
	go func() { _, err := client.Get(ctx, server.URL); done <- err }()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled request did not return promptly")
	}
}

func TestClientRejectsUnsafeURL(t *testing.T) {
	client := newTestClient(http.DefaultClient)
	for _, rawURL := range []string{"file:///tmp/report.pdf", "https:///missing-host", "://bad"} {
		if _, err := client.Get(context.Background(), rawURL); !errors.Is(err, ErrInvalidURL) {
			t.Errorf("Get(%q) error = %v", rawURL, err)
		}
	}
}

func TestClientClassifiesTLSCertificateErrors(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer server.Close()
	_, err := newTestClient(http.DefaultClient, WithRobotsDisabled()).Get(context.Background(), server.URL)
	if ClassOf(err) != ErrorTLS {
		t.Fatalf("class = %q, err = %v", ClassOf(err), err)
	}
	var certErr x509.UnknownAuthorityError
	var uerr *url.Error
	if !errors.As(err, &uerr) || !errors.As(err, &certErr) {
		t.Fatalf("TLS error does not preserve url/x509 chain: %v", err)
	}
}

func TestResponseBodyCloseReleasesHostConcurrency(t *testing.T) {
	firstStarted := make(chan struct{})
	allowFirst := make(chan struct{})
	secondStarted := make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			close(firstStarted)
			w.WriteHeader(http.StatusOK)
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			<-allowFirst
			_, _ = io.WriteString(w, "first")
		case 2:
			close(secondStarted)
			_, _ = io.WriteString(w, "second")
		}
	}))
	defer server.Close()
	client := newTestClient(server.Client(), WithRobotsDisabled())
	first, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	<-firstStarted
	done := make(chan error, 1)
	go func() { _, err := client.Get(context.Background(), server.URL); done <- err }()
	select {
	case <-secondStarted:
		t.Fatal("second request started before first body closed")
	case <-time.After(20 * time.Millisecond):
	}
	close(allowFirst)
	if err := first.Body.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-secondStarted:
	case <-time.After(time.Second):
		t.Fatal("second request did not start after body close")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestClientAlwaysUsesCapacityOnePerHost(t *testing.T) {
	firstStarted := make(chan struct{})
	allowFirst := make(chan struct{})
	secondStarted := make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			close(firstStarted)
			<-allowFirst
		case 2:
			close(secondStarted)
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()
	client := New(config.Config{CrawlerContact: "test@example.invalid", PerHostRPS: 1000, PerHostConcurrency: 2}, WithHTTPClient(server.Client()), WithRobotsDisabled(), WithMaxAttempts(1))
	firstDone := make(chan error, 1)
	go func() {
		response, err := client.Get(context.Background(), server.URL)
		if response.Body != nil {
			_ = response.Body.Close()
		}
		firstDone <- err
	}()
	<-firstStarted
	secondDone := make(chan error, 1)
	go func() {
		response, err := client.Get(context.Background(), server.URL)
		if response.Body != nil {
			_ = response.Body.Close()
		}
		secondDone <- err
	}()
	select {
	case <-secondStarted:
		t.Fatal("second request started before first request completed")
	case <-time.After(20 * time.Millisecond):
	}
	close(allowFirst)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-secondDone; err != nil {
		t.Fatal(err)
	}
}
