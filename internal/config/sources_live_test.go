package config_test

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/config"
	"trading-analyze/internal/fetch"
)

func TestLivePilotSeeds(t *testing.T) {
	if os.Getenv("LIVE_SOURCES") != "1" {
		t.Skip("set LIVE_SOURCES=1 for first-party smoke checks")
	}
	sources, err := config.LoadSources("../../configs/sources.yaml")
	if err != nil {
		t.Fatal(err)
	}
	client := fetch.New(config.Config{CrawlerContact: "trading-analyze-smoke/1.0 (+ops@example.invalid)", PerHostRPS: 1})
	for _, source := range sources {
		source := source
		t.Run(source.ID, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			response, err := client.Get(ctx, source.SeedURL)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode < 200 || response.StatusCode >= 400 {
				t.Fatalf("seed status = %d", response.StatusCode)
			}
			body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
			if err != nil {
				t.Fatal(err)
			}
			shape := strings.ToLower(string(body))
			if !strings.Contains(shape, "<html") && !strings.Contains(shape, "<!doctype") && !strings.Contains(strings.ToLower(response.Headers.Get("Content-Type")), "json") {
				t.Fatalf("seed has no recognizable page shape (content-type=%q)", response.Headers.Get("Content-Type"))
			}
		})
	}
}
