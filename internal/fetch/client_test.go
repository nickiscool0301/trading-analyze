package fetch

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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

func TestClientLogsRedactedURLAndStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer server.Close()
	var logs bytes.Buffer
	client := newTestClient(server.Client(), WithRobotsDisabled(), WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	_, _ = client.Get(context.Background(), server.URL+"/report?token=secret&password=pw")
	text := logs.String()
	if !strings.Contains(text, "fetch started") || !strings.Contains(text, "error_class=gone") {
		t.Fatalf("missing fetch fields: %s", text)
	}
	if strings.Contains(text, "token") || strings.Contains(text, "secret") || strings.Contains(text, "password") || strings.Contains(text, "pw") {
		t.Fatalf("fetch log leaked query secret: %s", text)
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

func TestClientPreservesForbiddenStatusFromRobotsFetch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, "page")
	}))
	defer server.Close()
	_, err := newTestClient(server.Client()).Get(context.Background(), server.URL)
	if !errors.Is(err, ErrAccessBlocked) {
		t.Fatalf("error = %v", err)
	}
	if status, ok := StatusOf(err); !ok || status != http.StatusForbidden {
		t.Fatalf("StatusOf(error) = %d, %v; want 403, true", status, ok)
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

func TestClientNeverShortensLongRetryAfterWithBackoffCap(t *testing.T) {
	var calls atomic.Int32
	var delays []time.Duration
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()
	client := newTestClient(server.Client(), WithRobotsDisabled(), WithMaxAttempts(2), WithBackoff(time.Second), WithJitter(func(time.Duration) time.Duration { return 0 }), WithSleep(func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}))
	response, err := client.Get(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if len(delays) != 1 || delays[0] != 60*time.Second {
		t.Fatalf("retry delays = %v", delays)
	}
}

func TestClientPreservesFinalURLAcrossSameHostRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "final")
	}))
	defer server.Close()
	response, err := newTestClient(server.Client(), WithRobotsDisabled()).Get(context.Background(), server.URL+"/start")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.FinalURL != server.URL+"/final" {
		t.Fatalf("FinalURL = %q", response.FinalURL)
	}
}

func TestSourcePolicyRejectsRedirectOutsideAllowedHosts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://evil.example/report.pdf", http.StatusFound)
	}))
	defer server.Close()
	client := newTestClient(server.Client(), WithRobotsDisabled())
	ctx := WithAllowedHosts(context.Background(), []string{"127.0.0.1"})
	if _, err := client.Get(ctx, server.URL+"/start"); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("redirect error = %v, want source policy rejection", err)
	}
}

func TestClientRejectsHTTPSDowngradeRedirect(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "insecure") }))
	defer destination.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL+"/report", http.StatusFound)
	}))
	defer source.Close()
	_, err := newTestClient(source.Client(), WithRobotsDisabled()).Get(context.Background(), source.URL+"/start")
	if !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("error = %v", err)
	}
}

func TestClientChecksRobotsOnCrossHostRedirectDestination(t *testing.T) {
	var destinationCalls atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = io.WriteString(w, "User-agent: *\nDisallow: /\n")
			return
		}
		destinationCalls.Add(1)
		_, _ = io.WriteString(w, "should not fetch")
	}))
	defer destination.Close()
	destinationURL := strings.Replace(destination.URL, "127.0.0.1", "localhost", 1)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		http.Redirect(w, r, destinationURL+"/report", http.StatusFound)
	}))
	defer source.Close()

	_, err := newTestClient(source.Client()).Get(context.Background(), source.URL+"/start")
	if !errors.Is(err, ErrRobotsDisallowed) {
		t.Fatalf("error = %v", err)
	}
	if destinationCalls.Load() != 0 {
		t.Fatalf("destination calls = %d", destinationCalls.Load())
	}
}

func TestClientStripsConditionalHeadersOnCrossHostRedirect(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "" || r.Header.Get("If-Modified-Since") != "" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = io.WriteString(w, "fresh destination")
	}))
	defer destination.Close()
	destinationURL := strings.Replace(destination.URL, "127.0.0.1", "localhost", 1)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destinationURL+"/report", http.StatusFound)
	}))
	defer source.Close()
	response, err := newTestClient(source.Client(), WithRobotsDisabled()).GetConditional(context.Background(), Request{URL: source.URL + "/start", ETag: `"source"`, ModifiedSince: "Mon, 01 Jan 2024 00:00:00 GMT"})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.NotModified {
		t.Fatal("cross-host redirect incorrectly returned 304")
	}
	body, err := io.ReadAll(response.Body)
	if err != nil || string(body) != "fresh destination" {
		t.Fatalf("body = %q, err = %v", body, err)
	}
}

func TestExponentialBackoffSaturatesExcessiveAttempts(t *testing.T) {
	for _, attempt := range []int{1, 2, 63, 64, 1000000} {
		if got := exponentialBackoff(time.Second, attempt); got != 30*time.Second && attempt >= 6 {
			t.Fatalf("attempt %d backoff = %v", attempt, got)
		}
	}
}

func TestClientBoundsRedirectCycles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		http.Redirect(w, r, r.URL.Path, http.StatusFound)
	}))
	defer server.Close()
	_, err := newTestClient(server.Client()).Get(context.Background(), server.URL+"/cycle")
	if ClassOf(err) != ErrorPermanent {
		t.Fatalf("class = %q, error = %v", ClassOf(err), err)
	}
}

func TestClientDrainsRetryableResponseBodyBeforeClose(t *testing.T) {
	var body *trackingBody
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body = &trackingBody{Reader: strings.NewReader("temporary body")}
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Status: "503 Service Unavailable", Header: make(http.Header), Body: body, Request: request}, nil
	})
	client := newTestClient(&http.Client{Transport: transport}, WithRobotsDisabled(), WithMaxAttempts(1))
	_, err := client.Get(context.Background(), "http://example.test/report")
	if !errors.Is(err, ErrTransient) {
		t.Fatalf("error = %v", err)
	}
	if body.reads == 0 || !body.closed {
		t.Fatalf("body reads = %d, closed = %t", body.reads, body.closed)
	}
}

func TestNormalizeHostUnifiesPortsTrailingDotsAndIPv6Aliases(t *testing.T) {
	cases := []struct{ raw, want string }{
		{"http://Example.COM:80/report", "example.com"},
		{"https://example.com:443/report", "example.com"},
		{"http://example.com:8080/report", "example.com"},
		{"http://[2001:DB8::1]:80/report", "2001:db8::1"},
		{"http://[2001:db8::1]/report", "2001:db8::1"},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := normalizeHost(u); got != tc.want {
			t.Errorf("normalizeHost(%q) = %q, want %q", tc.raw, got, tc.want)
		}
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

type trackingBody struct {
	*strings.Reader
	reads  int
	closed bool
}

func (b *trackingBody) Read(p []byte) (int, error) { b.reads++; return b.Reader.Read(p) }
func (b *trackingBody) Close() error               { b.closed = true; return nil }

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
