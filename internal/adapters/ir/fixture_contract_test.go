package ir

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
)

func TestPilotFixtureContractIsSharedByHTMLAndBrowserAdapters(t *testing.T) {
	for _, ticker := range []string{"ACB", "BSR", "FPT", "HPG", "VIC"} {
		t.Run(ticker, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "pilot", tickerToFile(ticker)))
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
			defer server.Close()
			source := domain.Source{ID: "ir-" + ticker, SeedURL: server.URL + "/ir", AdapterKind: domain.AdapterHTML}
			issuer := domain.Issuer{ID: "issuer-" + ticker, Ticker: ticker}
			window := adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)}
			htmlCandidates, err := NewHTMLAdapter(testFetcher{client: server.Client()}).Discover(context.Background(), source, issuer, window)
			if err != nil {
				t.Fatal(err)
			}
			renderer := rendererStub{html: string(body)}
			browserCandidates, err := NewBrowserAdapter(&renderer, testFetcher{client: server.Client()}).Discover(context.Background(), source, issuer, window)
			if err != nil {
				t.Fatal(err)
			}
			assertPilotCandidates(t, htmlCandidates, source, issuer)
			assertPilotCandidates(t, browserCandidates, source, issuer)
			if !reflect.DeepEqual(candidateShape(htmlCandidates), candidateShape(browserCandidates)) {
				t.Fatalf("HTML/browser candidates differ:\\nhtml=%+v\\nbrowser=%+v", htmlCandidates, browserCandidates)
			}
		})
	}
}

func assertPilotCandidates(t *testing.T, candidates []domain.Candidate, source domain.Source, issuer domain.Issuer) {
	t.Helper()
	if len(candidates) != 2 {
		t.Fatalf("candidates = %+v, want annual and quarterly only", candidates)
	}
	for _, candidate := range candidates {
		if candidate.SourceID != source.ID || candidate.IssuerID != issuer.ID || candidate.LandingURL != source.SeedURL || candidate.ArtifactURL == "" || candidate.OriginalTitle == "" {
			t.Fatalf("candidate lost provenance: %+v", candidate)
		}
		if candidate.PublishedAt == nil {
			t.Fatalf("explicit publication date missing: %+v", candidate)
		}
	}
	if !candidates[0].PublishedAt.Equal(time.Date(2026, 1, 25, 9, 30, 0, 0, time.UTC)) || !candidates[1].PublishedAt.Equal(time.Date(2025, 5, 2, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("candidates are not ordered/date-preserving: %+v", candidates)
	}
}

func candidateShape(candidates []domain.Candidate) []string {
	shape := make([]string, len(candidates))
	for i, candidate := range candidates {
		shape[i] = candidate.ArtifactURL + "|" + candidate.OriginalTitle + "|" + candidate.PublishedAt.Format(time.RFC3339)
	}
	return shape
}

func tickerToFile(ticker string) string { return strings.ToLower(ticker) + ".html" }
