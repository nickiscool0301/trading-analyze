package ir

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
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
			artifactServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
			defer server.Close()
			defer artifactServer.Close()
			artifactURL, err := url.Parse(artifactServer.URL)
			if err != nil {
				t.Fatal(err)
			}
			artifactHost := artifactURL.Hostname()
			body = bytes.ReplaceAll(body, []byte("https://files.example.test"), []byte(artifactServer.URL))
			source := domain.Source{ID: "ir-" + ticker, SeedURL: server.URL + "/ir", AdapterKind: domain.AdapterHTML, AllowedArtifactHosts: []string{artifactHost}}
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
			assertPilotCandidates(t, htmlCandidates, source, issuer, artifactServer.URL, ticker)
			assertPilotCandidates(t, browserCandidates, source, issuer, artifactServer.URL, ticker)
			if !reflect.DeepEqual(candidateShape(htmlCandidates), candidateShape(browserCandidates)) {
				t.Fatalf("HTML/browser candidates differ:\\nhtml=%+v\\nbrowser=%+v", htmlCandidates, browserCandidates)
			}
		})
	}
}

func assertPilotCandidates(t *testing.T, candidates []domain.Candidate, source domain.Source, issuer domain.Issuer, artifactBaseURL, ticker string) {
	t.Helper()
	if len(candidates) != 3 {
		t.Fatalf("candidates = %+v, want annual, quarterly, and permitted cross-host artifacts", candidates)
	}
	seedURL, err := url.Parse(source.SeedURL)
	if err != nil {
		t.Fatal(err)
	}
	localBaseURL := seedURL.Scheme + "://" + seedURL.Host
	want := []struct {
		artifactURL string
		title       string
		publishedAt time.Time
	}{
		{localBaseURL + "/reports/" + strings.ToLower(ticker) + "-annual-2025.pdf", "Download annual", time.Date(2026, 1, 25, 9, 30, 0, 0, time.UTC)},
		{localBaseURL + "/reports/" + strings.ToLower(ticker) + "-q1-2025.pdf", "Download quarter", time.Date(2025, 5, 2, 8, 0, 0, 0, time.UTC)},
		{artifactBaseURL + "/reports/" + strings.ToLower(ticker) + "-cross.pdf", "Download permitted", time.Date(2025, 6, 15, 8, 0, 0, 0, time.UTC)},
	}
	sort.Slice(want, func(i, j int) bool { return want[i].artifactURL < want[j].artifactURL })
	for i, candidate := range candidates {
		if candidate.ID != "" {
			t.Fatalf("candidate ID = %q, want database to assign it", candidate.ID)
		}
		if candidate.SourceID != source.ID || candidate.IssuerID != issuer.ID || candidate.LandingURL != source.SeedURL || candidate.ArtifactURL == "" || candidate.OriginalTitle == "" {
			t.Fatalf("candidate lost provenance: %+v", candidate)
		}
		if candidate.ArtifactURL != want[i].artifactURL || candidate.OriginalTitle != want[i].title || candidate.PublishedAt == nil || !candidate.PublishedAt.Equal(want[i].publishedAt) {
			t.Fatalf("candidate[%d] = %+v, want URL=%q title=%q PublishedAt=%s", i, candidate, want[i].artifactURL, want[i].title, want[i].publishedAt)
		}
		if strings.Contains(candidate.ArtifactURL, "evil.example") {
			t.Fatalf("disallowed cross-host artifact accepted: %+v", candidate)
		}
		if candidate.Metadata["candidate_key"] != candidateID(source.ID, candidate.ArtifactURL) {
			t.Fatalf("candidate key = %v, want deterministic source/artifact key", candidate.Metadata["candidate_key"])
		}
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
