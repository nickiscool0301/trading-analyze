package adapters_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/publicsuffix"
	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
)

var hrefRE = regexp.MustCompile(`(?i)(?:href|src)=["']([^"']+)["']`)

func TestLiveVN30Seeds(t *testing.T) {
	if os.Getenv("LIVE_SOURCES") != "1" {
		t.Skip("set LIVE_SOURCES=1 for first-party smoke checks")
	}
	sources, err := config.LoadSources("../../configs/sources.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sources = filterLiveSources(t, sources)
	client := fetch.New(config.Config{CrawlerContact: "trading-analyze-smoke/1.0 (+ops@example.invalid)", PerHostRPS: 1})
	for _, source := range sources {
		source := source
		t.Run(source.ID, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			result := checkLiveSource(ctx, client, source)
			t.Logf("source=%s ticker=%s adapter=%s http=%s final_url=%s artifact_host=%s outcome=%s", source.ID, source.Ticker, source.AdapterKind, result.httpStatus, result.finalURL, result.artifactHost, result.outcome)
			if result.err != nil {
				t.Fatal(result.err)
			}
		})
	}
}

type liveResult struct {
	httpStatus   string
	finalURL     string
	artifactHost string
	outcome      string
	err          error
}

func checkLiveSource(ctx context.Context, client *fetch.Client, source domain.Source) liveResult {
	response, err := client.Get(ctx, source.SeedURL)
	if err != nil {
		outcome := "network/timeout"
		if errors.Is(err, fetch.ErrAccessBlocked) {
			outcome = "blocked/access-denied"
		}
		httpStatus := "unknown"
		if status, ok := fetch.StatusOf(err); ok {
			httpStatus = strconv.Itoa(status)
		}
		if errors.Is(err, fetch.ErrAccessBlocked) || errors.Is(err, fetch.ErrTransient) {
			return liveResult{httpStatus: httpStatus, outcome: outcome}
		}
		return liveResult{httpStatus: httpStatus, outcome: outcome, err: fmt.Errorf("%s: %w", source.ID, err)}
	}
	defer response.Body.Close()
	result := liveResult{httpStatus: fmt.Sprint(response.StatusCode), finalURL: safeURL(response.FinalURL), outcome: "page-shape"}
	final, parseErr := url.Parse(response.FinalURL)
	if parseErr != nil || final.Scheme != "https" {
		result.err = fmt.Errorf("%s: non-HTTPS final URL %q", source.ID, response.FinalURL)
		return result
	}
	seed, _ := url.Parse(source.SeedURL)
	if !sameFirstPartyRedirect(seed.Hostname(), final.Hostname(), source.AllowedArtifactHosts) {
		result.err = fmt.Errorf("%s: non-first-party redirect to %q", source.ID, final.Hostname())
		return result
	}
	body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		result.outcome = "network/timeout: body-read"
		return result
	}
	shape := strings.ToLower(string(body))
	contentType := strings.ToLower(response.Headers.Get("Content-Type"))
	if strings.Contains(shape, "captcha") || strings.Contains(shape, "recaptcha") || strings.Contains(shape, "challenge") {
		result.outcome = "blocked/captcha"
	} else if !strings.Contains(shape, "<html") && !strings.Contains(shape, "<!doctype") && !strings.Contains(contentType, "json") {
		result.outcome = "page-shape-unrecognized"
	}
	result.artifactHost = visibleArtifactHost(response.FinalURL, string(body), source.AllowedArtifactHosts)
	return result
}

func sameFirstPartyRedirect(seedHost, finalHost string, allowed []string) bool {
	if allowedHost(finalHost, allowed) || strings.EqualFold(seedHost, finalHost) {
		return true
	}
	seedDomain, seedErr := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(seedHost))
	finalDomain, finalErr := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(finalHost))
	return seedErr == nil && finalErr == nil && seedDomain == finalDomain
}

func filterLiveSources(t *testing.T, sources []domain.Source) []domain.Source {
	filter := strings.TrimSpace(os.Getenv("LIVE_SOURCES_FILTER"))
	if filter == "" {
		return sources
	}
	wanted := map[string]bool{}
	for _, value := range strings.Split(filter, ",") {
		wanted[strings.ToUpper(strings.TrimSpace(value))] = true
	}
	filtered := make([]domain.Source, 0, len(sources))
	for _, source := range sources {
		if wanted[strings.ToUpper(source.ID)] || wanted[strings.ToUpper(source.Ticker)] {
			filtered = append(filtered, source)
		}
	}
	if len(filtered) == 0 {
		t.Fatalf("LIVE_SOURCES_FILTER=%q selected no sources", filter)
	}
	return filtered
}

func safeURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "<invalid>"
	}
	return parsed.Scheme + "://" + parsed.Host + parsed.EscapedPath()
}

func allowedHost(host string, allowed []string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, candidate := range allowed {
		if host == strings.ToLower(strings.TrimSuffix(candidate, ".")) {
			return true
		}
	}
	return false
}

func visibleArtifactHost(seed, body string, allowed []string) string {
	base, err := url.Parse(seed)
	if err != nil {
		return ""
	}
	hosts := append([]string(nil), allowed...)
	sort.Strings(hosts)
	for _, match := range hrefRE.FindAllStringSubmatch(body, -1) {
		candidate, err := base.Parse(match[1])
		if err == nil && allowedHost(candidate.Hostname(), hosts) && candidate.Hostname() != base.Hostname() {
			return strings.ToLower(candidate.Hostname())
		}
	}
	return ""
}
