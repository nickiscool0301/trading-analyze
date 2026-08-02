package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
