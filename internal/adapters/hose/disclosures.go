package hose

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"trading-analyze/internal/adapters"
	"trading-analyze/internal/adapters/ir"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/logging"
)

var ErrAmbiguousControl = errors.New("ambiguous HOSE form control")

type controlCandidate struct {
	ID              string
	AriaLabel       string
	Placeholder     string
	AssociatedLabel string
	LocalText       string
}

func chooseControl(controls []controlCandidate, wanted string) (controlCandidate, error) {
	wanted = normalizeText(wanted)
	bestScore := 0
	var matches []controlCandidate
	for _, control := range controls {
		score := controlScore(control, wanted)
		if score == 0 {
			continue
		}
		if score > bestScore {
			bestScore = score
			matches = []controlCandidate{control}
		} else if score == bestScore {
			matches = append(matches, control)
		}
	}
	if len(matches) == 0 {
		return controlCandidate{}, fmt.Errorf("HOSE form control not found: %s", wanted)
	}
	if len(matches) > 1 {
		return controlCandidate{}, ErrAmbiguousControl
	}
	return matches[0], nil
}

func controlScore(control controlCandidate, wanted string) int {
	if normalizeText(control.AriaLabel) == wanted && wanted != "" {
		return 400
	}
	if normalizeText(control.Placeholder) == wanted && wanted != "" {
		return 390
	}
	if normalizeText(control.AssociatedLabel) == wanted && wanted != "" {
		return 380
	}
	if normalizeText(control.LocalText) == wanted && wanted != "" {
		return 200
	}
	if strings.Contains(normalizeText(control.LocalText), wanted) && wanted != "" {
		return 100
	}
	return 0
}

type DisclosureBrowser interface {
	Search(context.Context, string, string, adapters.DateWindow, *regexp.Regexp) ([][]byte, error)
}

type htmlProvider interface {
	HTML(context.Context, string) (string, error)
}

type DisclosureAdapter struct {
	browser DisclosureBrowser
	fetcher Fetcher
	logger  *slog.Logger
}

type Fetcher interface {
	Get(context.Context, string) (fetch.Response, error)
}

type ErrSourceDrift = adapters.ErrSourceDrift

func NewDisclosureAdapter(browser DisclosureBrowser, fetcher Fetcher, loggers ...*slog.Logger) *DisclosureAdapter {
	var logger *slog.Logger
	if len(loggers) > 0 {
		logger = loggers[0]
	}
	return &DisclosureAdapter{browser: browser, fetcher: fetcher, logger: logger}
}

func (a *DisclosureAdapter) Discover(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) (items []domain.Candidate, err error) {
	var adapterLogger *slog.Logger
	if a != nil {
		adapterLogger = a.logger
	}
	logger := logging.Logger(logging.WithIDs(ctx, logging.IDs{SourceID: source.ID, IssuerID: issuer.ID}), adapterLogger).With("adapter_kind", string(domain.AdapterHOSEDisclosures))
	logger.Info("adapter discover started")
	defer func() {
		if err != nil {
			logger.Error("adapter discover failed", "error", err)
		} else {
			logger.Info("adapter discover completed", "candidate_count", len(items))
		}
	}()
	if a == nil || a.browser == nil {
		return nil, errors.New("nil disclosure browser")
	}
	seed, err := validateURL(source.SeedURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(issuer.Ticker) == "" {
		return nil, errors.New("issuer ticker is required")
	}
	bodies, err := a.browser.Search(ctx, source.SeedURL, issuer.Ticker, window, regexp.MustCompile(`(?i)/(disclosure|news|article|issuer)/`))
	if err != nil {
		return nil, err
	}
	records := make([]Record, 0)
	for _, body := range bodies {
		found, parseErr := ExtractRecords(body, defaultAliases)
		if parseErr != nil {
			return nil, fmt.Errorf("decode HOSE disclosure response: %w", parseErr)
		}
		records = append(records, found...)
	}
	if len(records) == 0 {
		return nil, a.sourceDrift(ctx, source.SeedURL, "no recognizable disclosure records")
	}
	allowed := map[string]bool{normalizeHost(seed.Hostname()): true}
	for _, host := range source.AllowedArtifactHosts {
		allowed[normalizeHost(host)] = true
	}
	seen := map[string]bool{}
	items = make([]domain.Candidate, 0)
	for _, record := range records {
		if normalizeTicker(record.Ticker) != normalizeTicker(issuer.Ticker) || !withinWindow(record.Date, window) || !ir.HasFinancialStatementToken(record.Title) {
			continue
		}
		artifact, err := seed.Parse(strings.TrimSpace(record.URL))
		if err != nil || !isHTTPURL(artifact) || !allowed[normalizeHost(artifact.Hostname())] {
			continue
		}
		artifactURL := artifact.String()
		if seen[artifactURL] {
			continue
		}
		seen[artifactURL] = true
		publishedAt := record.Date.UTC()
		items = append(items, domain.Candidate{SourceID: source.ID, IssuerID: issuer.ID, PublishedAt: &publishedAt, LandingURL: source.SeedURL, ArtifactURL: artifactURL, OriginalTitle: record.Title, Metadata: map[string]any{"published_at": publishedAt.Format(time.RFC3339)}})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ArtifactURL < items[j].ArtifactURL })
	return items, nil
}

func (a *DisclosureAdapter) Fetch(ctx context.Context, source domain.Source, candidate domain.Candidate) (adapters.FetchedDocument, error) {
	if a == nil || a.fetcher == nil {
		return adapters.FetchedDocument{}, errors.New("nil fetcher")
	}
	response, err := a.fetcher.Get(fetch.WithSourceHosts(ctx, source.SeedURL, source.AllowedArtifactHosts), candidate.ArtifactURL)
	if err != nil {
		return adapters.FetchedDocument{}, err
	}
	return adapters.FetchedDocument{Candidate: candidate, Body: response.Body, FinalURL: response.FinalURL, StatusCode: response.StatusCode, Headers: response.Headers}, nil
}

func (a *DisclosureAdapter) sourceDrift(ctx context.Context, seed, reason string) error {
	html := ""
	fingerprintError := "HTML fingerprint unavailable"
	if provider, ok := a.browser.(htmlProvider); ok {
		fingerprintError = ""
		var err error
		html, err = provider.HTML(ctx, seed)
		if err != nil {
			fingerprintError = err.Error()
			html = ""
		}
	}
	sum := sha256.Sum256([]byte(html))
	if fingerprintError != "" {
		return &ErrSourceDrift{FingerprintError: fingerprintError, Reason: reason}
	}
	return &ErrSourceDrift{Fingerprint: hex.EncodeToString(sum[:]), HTMLBytes: len(html), Reason: reason}
}

func parseHOSEDate(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05", "2006-01-02", "02/01/2006", "02-01-2006"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported HOSE date %q", raw)
}

// withinWindow compares inclusive UTC calendar dates, not instants. This keeps a
// Dec 31 publication inside a window whose To value is Dec 31 at midnight.
func withinWindow(value time.Time, window adapters.DateWindow) bool {
	valueDate := calendarDateUTC(value)
	fromDate := calendarDateUTC(window.From)
	toDate := calendarDateUTC(window.To)
	return !valueDate.Before(fromDate) && !valueDate.After(toDate)
}

func validDateWindow(window adapters.DateWindow) bool {
	return !calendarDateUTC(window.From).After(calendarDateUTC(window.To))
}

func calendarDateUTC(value time.Time) time.Time {
	value = value.UTC()
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}
func normalizeTicker(value string) string { return strings.ToUpper(strings.TrimSpace(value)) }
func sameExactValue(a, b string) bool     { return normalizeTicker(a) == normalizeTicker(b) }
func hasNormalizedLabel(value, wanted string) bool {
	return normalizeText(value) == normalizeText(wanted)
}

func normalizeText(value string) string {
	value = strings.ToLower(norm.NFD.String(value))
	var b strings.Builder
	for _, r := range value {
		if r == 'đ' {
			r = 'd'
		}
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
func normalizeHost(value string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), ".")
}
func validateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || !isHTTPURL(u) {
		return nil, fmt.Errorf("invalid HTTP URL: %q", raw)
	}
	return u, nil
}
func isHTTPURL(u *url.URL) bool {
	return u != nil && (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && u.Hostname() != "" && u.User == nil
}

var _ adapters.SourceAdapter = (*DisclosureAdapter)(nil)
