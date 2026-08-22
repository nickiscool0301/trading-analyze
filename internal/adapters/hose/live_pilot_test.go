package hose

import (
	"context"
	"os"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
)

// TestLivePilotDisclosures is opt-in because it calls first-party HOSE APIs.
func TestLivePilotDisclosures(t *testing.T) {
	if os.Getenv("LIVE_PILOT") != "1" {
		t.Skip("set LIVE_PILOT=1 for first-party pilot checks")
	}
	client := fetch.New(config.Config{CrawlerContact: "trading-analyze-pilot/1.0 (+ops@example.invalid)", PerHostRPS: 1})
	adapter := NewDisclosureAdapter(nil, client)
	window := adapters.DateWindow{
		From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2025, 12, 31, 23, 59, 59, 0, time.UTC),
	}
	source := domain.Source{
		ID:                   "hose-disclosures",
		SeedURL:              "https://www.hsx.vn/vi/thong-tin-cong-bo",
		AllowedArtifactHosts: []string{"staticfile.hsx.vn"},
	}
	for _, ticker := range []string{"ACB", "BSR", "FPT", "HPG", "VIC"} {
		t.Run(ticker, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			items, err := adapter.Discover(ctx, source, domain.Issuer{ID: "pilot-" + ticker, Ticker: ticker}, window)
			if err != nil {
				t.Fatal(err)
			}
			if len(items) == 0 {
				t.Fatalf("no financial-report candidates discovered for %s", ticker)
			}
			t.Logf("ticker=%s candidates=%d", ticker, len(items))
		})
	}
}
