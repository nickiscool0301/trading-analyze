package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"trading-analyze/internal/config"
)

func TestClientRefusesRobotsDisallow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte("User-agent: *\nDisallow: /private/\n"))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := newTestClient(server.Client())
	_, err := client.Get(context.Background(), server.URL+"/private/report.pdf")
	if !errors.Is(err, ErrRobotsDisallowed) {
		t.Fatalf("got %v", err)
	}
}

func TestClientAllowsCrawlWhenRobotsIsNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	response, err := newTestClient(server.Client()).Get(context.Background(), server.URL+"/report.pdf")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
}

func TestRobotsTemporaryFailureBlocksUntilRetryWindow(t *testing.T) {
	var robotsCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			robotsCalls++
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	now := time.Now()
	client := newTestClient(server.Client(), WithNow(func() time.Time { return now }), WithRobotsRetryWindow(time.Hour))
	_, firstErr := client.Get(context.Background(), server.URL+"/report.pdf")
	if ClassOf(firstErr) != ErrorTransient {
		t.Fatalf("first robots error class = %q, err %v", ClassOf(firstErr), firstErr)
	}
	_, secondErr := client.Get(context.Background(), server.URL+"/report.pdf")
	if ClassOf(secondErr) != ErrorTransient || robotsCalls != 1 {
		t.Fatalf("second robots result = %v, calls = %d", secondErr, robotsCalls)
	}
}

func TestRobotsReadFailureIsCachedAsBlocked(t *testing.T) {
	var calls atomic.Int32
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: make(http.Header), Body: &trackingReadErrorBody{}, Request: request}, nil
	})
	client := newTestClient(&http.Client{Transport: transport}, WithRobotsRetryWindow(time.Hour))
	for i := 0; i < 2; i++ {
		_, err := client.Get(context.Background(), "http://issuer.example/report")
		if ClassOf(err) != ErrorTransient {
			t.Fatalf("attempt %d class = %q, err = %v", i, ClassOf(err), err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("robots calls = %d", calls.Load())
	}
}

func TestRedirectedRobotsPolicyIsApplied(t *testing.T) {
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.Redirect(w, r, "/robots-target", http.StatusFound)
			return
		}
		if r.URL.Path == "/robots-target" {
			_, _ = io.WriteString(w, "User-agent: *\nDisallow: /\n")
			return
		}
		t.Fatal("target request bypassed redirected robots policy")
	}))
	defer source.Close()
	_, err := newTestClient(source.Client()).Get(context.Background(), source.URL+"/report")
	if !errors.Is(err, ErrRobotsDisallowed) {
		t.Fatalf("error = %v", err)
	}
}

func TestCrossHostRobotsRedirectIsRejected(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "User-agent: *\nDisallow: /\n")
	}))
	defer destination.Close()
	destinationURL := strings.Replace(destination.URL, "127.0.0.1", "localhost", 1)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.Redirect(w, r, destinationURL+"/robots.txt", http.StatusFound)
			return
		}
		t.Fatal("target request bypassed robots redirect policy")
	}))
	defer source.Close()
	_, err := newTestClient(source.Client()).Get(context.Background(), source.URL+"/report")
	if !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("error = %v", err)
	}
}

func TestMalformedRobotsIsCachedAsBlocked(t *testing.T) {
	var calls atomic.Int32
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: make(http.Header), Body: io.NopCloser(strings.NewReader("Disallow: /\nUser-agent: bot")), Request: request}, nil
	})
	client := newTestClient(&http.Client{Transport: transport}, WithRobotsRetryWindow(time.Hour))
	for i := 0; i < 2; i++ {
		_, err := client.Get(context.Background(), "http://malformed.example/report")
		if ClassOf(err) != ErrorTransient {
			t.Fatalf("attempt %d class = %q, err = %v", i, ClassOf(err), err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("robots calls = %d", calls.Load())
	}
}

func TestRobotsCloseFailureIsCachedAsBlocked(t *testing.T) {
	var calls atomic.Int32
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: make(http.Header), Body: &closeErrorBody{}, Request: request}, nil
	})
	client := newTestClient(&http.Client{Transport: transport}, WithRobotsRetryWindow(time.Hour))
	for i := 0; i < 2; i++ {
		_, err := client.Get(context.Background(), "http://close-error.example/report")
		if ClassOf(err) != ErrorTransient {
			t.Fatalf("attempt %d class = %q, err = %v", i, ClassOf(err), err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("robots calls = %d", calls.Load())
	}
}

type closeErrorBody struct{}

func (*closeErrorBody) Read([]byte) (int, error) { return 0, io.EOF }
func (*closeErrorBody) Close() error             { return errors.New("close failure") }

func TestConcurrentRobotsMissFetchesOnce(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			calls.Add(1)
			close(started)
			<-release
			_, _ = io.WriteString(w, "User-agent: *\nDisallow: /\n")
			return
		}
		t.Fatal("target request bypassed robots")
	}))
	defer server.Close()
	client := newTestClient(server.Client())
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := client.Get(context.Background(), server.URL+"/report"); errs <- err }()
	}
	<-started
	time.Sleep(10 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("robots calls while blocked = %d", calls.Load())
	}
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if !errors.Is(err, ErrRobotsDisallowed) {
			t.Errorf("error = %v", err)
		}
	}
}

type trackingReadErrorBody struct{}

func (*trackingReadErrorBody) Read([]byte) (int, error) { return 0, errors.New("read failure") }
func (*trackingReadErrorBody) Close() error             { return nil }

func newTestClient(httpClient *http.Client, options ...Option) *Client {
	cfg := config.Config{CrawlerContact: "test@example.invalid", PerHostRPS: 1000, PerHostConcurrency: 1}
	options = append([]Option{WithHTTPClient(httpClient), WithRobotsUserAgent("test-agent")}, options...)
	return New(cfg, options...)
}

func TestClientSetsCrawlerUserAgent(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		got = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(strings.TrimSpace(got)))
	}))
	defer server.Close()
	response, err := newTestClient(server.Client()).Get(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if got != "test-agent" {
		t.Fatalf("User-Agent = %q", got)
	}
}
