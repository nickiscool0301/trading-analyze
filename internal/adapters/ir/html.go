package ir

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/text/unicode/norm"
	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/logging"
)

type Fetcher interface {
	Get(context.Context, string) (fetch.Response, error)
}

type HTMLAdapter struct {
	fetcher Fetcher
	logger  *slog.Logger
}

func NewHTMLAdapter(fetcher Fetcher, loggers ...*slog.Logger) *HTMLAdapter {
	var logger *slog.Logger
	if len(loggers) > 0 {
		logger = loggers[0]
	}
	return &HTMLAdapter{fetcher: fetcher, logger: logger}
}

func (a *HTMLAdapter) Discover(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) (items []domain.Candidate, err error) {
	discoveryCtx, cancel := context.WithTimeout(ctx, maxIRDiscoveryDuration)
	defer cancel()
	ctx = discoveryCtx
	var adapterLogger *slog.Logger
	if a != nil {
		adapterLogger = a.logger
	}
	logger := logging.Logger(logging.WithIDs(ctx, logging.IDs{SourceID: source.ID, IssuerID: issuer.ID}), adapterLogger).With("adapter_kind", string(domain.AdapterHTML))
	logger.Info("adapter discover started")
	defer func() {
		if err != nil {
			logger.Error("adapter discover failed", "error", err)
		} else {
			logger.Info("adapter discover completed", "candidate_count", len(items))
		}
	}()
	if a == nil || a.fetcher == nil {
		return nil, errors.New("nil fetcher")
	}
	if _, err := validateHTTPURL(source.SeedURL); err != nil {
		return nil, err
	}
	response, err := a.fetcher.Get(fetch.WithSourceHosts(ctx, source.SeedURL, source.AllowedArtifactHosts), source.SeedURL)
	if err != nil {
		return nil, err
	}
	if response.Body == nil {
		return nil, errors.New("fetch response has nil body")
	}
	body, err := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if err != nil || closeErr != nil {
		return nil, errors.Join(err, closeErr)
	}
	items, err = discoverPageAt(source, issuer, window, source.SeedURL, body)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 && blockedPage(body) {
		return nil, fmt.Errorf("%w: challenge or CAPTCHA page", adapters.ErrAccessBlocked)
	}
	seenPages := map[string]bool{source.SeedURL: true}
	queuedPages := map[string]bool{source.SeedURL: true}
	pageURLs := appendUniqueURLs(nil, paginationLinks(source.SeedURL, body), queuedPages)
	landingURLs := appendUniqueURLs(nil, reportPageLinks(source.SeedURL, body), queuedPages)
	for page := 0; page < maxIRPaginationPages-1 && len(pageURLs) > 0; page++ {
		pageURL := pageURLs[0]
		pageURLs = pageURLs[1:]
		if seenPages[pageURL] {
			continue
		}
		seenPages[pageURL] = true
		pageResponse, fetchErr := a.fetcher.Get(fetch.WithSourceHosts(ctx, source.SeedURL, source.AllowedArtifactHosts), pageURL)
		if fetchErr != nil {
			return nil, fetchErr
		}
		if pageResponse.Body == nil {
			return nil, errors.New("pagination response has nil body")
		}
		pageBody, readErr := io.ReadAll(pageResponse.Body)
		closeErr := pageResponse.Body.Close()
		if readErr != nil || closeErr != nil {
			return nil, errors.Join(readErr, closeErr)
		}
		pageItems, discoverErr := discoverPageAt(source, issuer, window, pageURL, pageBody)
		if discoverErr != nil {
			return nil, discoverErr
		}
		items = appendUniqueCandidates(items, pageItems)
		pageURLs = appendUniqueURLs(pageURLs, paginationLinks(pageURL, pageBody), queuedPages)
		landingURLs = appendUniqueURLs(landingURLs, reportPageLinks(pageURL, pageBody), queuedPages)
	}
	for page := 0; page < maxIRLandingPages && len(landingURLs) > 0; page++ {
		pageURL := landingURLs[0]
		landingURLs = landingURLs[1:]
		if seenPages[pageURL] {
			continue
		}
		seenPages[pageURL] = true
		pageResponse, fetchErr := a.fetcher.Get(fetch.WithSourceHosts(ctx, source.SeedURL, source.AllowedArtifactHosts), pageURL)
		if fetchErr != nil {
			return nil, fetchErr
		}
		if pageResponse.Body == nil {
			return nil, errors.New("report page response has nil body")
		}
		pageBody, readErr := io.ReadAll(pageResponse.Body)
		closeErr := pageResponse.Body.Close()
		if readErr != nil || closeErr != nil {
			return nil, errors.Join(readErr, closeErr)
		}
		pageItems, discoverErr := discoverPageAt(source, issuer, window, pageURL, pageBody)
		if discoverErr != nil {
			return nil, discoverErr
		}
		items = appendUniqueCandidates(items, pageItems)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ArtifactURL < items[j].ArtifactURL })
	return items, nil
}

const maxIRPaginationPages = 10
const maxIRLandingPages = 20

const maxIRDiscoveryDuration = 45 * time.Second

func discoverPage(source domain.Source, issuer domain.Issuer, window adapters.DateWindow, body []byte) ([]domain.Candidate, error) {
	return discoverPageAt(source, issuer, window, source.SeedURL, body)
}

func discoverPageAt(source domain.Source, issuer domain.Issuer, window adapters.DateWindow, landingURL string, body []byte) ([]domain.Candidate, error) {
	pageSource := source
	pageSource.SeedURL = landingURL
	sum := sha256.Sum256(body)
	return discoverLinks(pageSource, issuer, window, string(body), hex.EncodeToString(sum[:]))
}

func appendUniqueCandidates(existing, additions []domain.Candidate) []domain.Candidate {
	seen := make(map[string]bool, len(existing)+len(additions))
	for _, item := range existing {
		seen[item.ArtifactURL] = true
	}
	for _, item := range additions {
		if !seen[item.ArtifactURL] {
			existing = append(existing, item)
			seen[item.ArtifactURL] = true
		}
	}
	return existing
}

func appendUniqueURLs(existing, additions []string, queued map[string]bool) []string {
	for _, item := range additions {
		item = canonicalPageURL(item)
		if item == "" || queued[item] {
			continue
		}
		queued[item] = true
		existing = append(existing, item)
	}
	return existing
}

func canonicalPageURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	parsed.Fragment = ""
	return parsed.String()
}

func paginationLinks(baseURL string, body []byte) []string {
	base, err := url.Parse(baseURL)
	if err != nil || !isHTTPURL(base) {
		return nil
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	links := make([]string, 0, 1)
	doc.Find("a[href], link[rel]").Each(func(_ int, selection *goquery.Selection) {
		href, ok := selection.Attr("href")
		if !ok {
			return
		}
		candidate, parseErr := base.Parse(strings.TrimSpace(href))
		if parseErr != nil || !isHTTPURL(candidate) || !strings.EqualFold(candidate.Hostname(), base.Hostname()) || isArtifact(candidate) {
			return
		}
		text := strings.ToLower(strings.Join([]string{selection.Text(), attr(selection, "rel"), attr(selection, "aria-label"), attr(selection, "title")}, " "))
		if !containsPaginationMarker(text) || seen[candidate.String()] {
			return
		}
		seen[candidate.String()] = true
		links = append(links, candidate.String())
	})
	return links
}

func reportPageLinks(baseURL string, body []byte) []string {
	base, err := url.Parse(baseURL)
	if err != nil || !isHTTPURL(base) {
		return nil
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	links := make([]string, 0)
	doc.Find("a[href]").Each(func(_ int, selection *goquery.Selection) {
		href, ok := selection.Attr("href")
		if !ok {
			return
		}
		candidate, parseErr := base.Parse(strings.TrimSpace(href))
		if parseErr != nil || !isHTTPURL(candidate) || !strings.EqualFold(candidate.Hostname(), base.Hostname()) || isArtifact(candidate) {
			return
		}
		if candidate.String() == base.String() || !hasFinancialStatementToken(selection.Text()+" "+candidate.Path) || seen[candidate.String()] {
			return
		}
		seen[candidate.String()] = true
		links = append(links, candidate.String())
	})
	return links
}

func attr(selection *goquery.Selection, name string) string {
	value, _ := selection.Attr(name)
	return value
}

func containsPaginationMarker(value string) bool {
	for _, marker := range []string{"next", "older", "trang sau", "trang tiep", "tiep theo", "›", "»"} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

func blockedPage(body []byte) bool {
	value := strings.ToLower(string(body))
	for _, marker := range []string{"captcha", "recaptcha", "access denied", "challenge-platform", "cf-chl-"} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

func (a *HTMLAdapter) Fetch(ctx context.Context, source domain.Source, candidate domain.Candidate) (adapters.FetchedDocument, error) {
	return fetchCandidate(fetch.WithSourceHosts(ctx, source.SeedURL, source.AllowedArtifactHosts), a.fetcher, candidate)
}

func discoverLinks(source domain.Source, issuer domain.Issuer, window adapters.DateWindow, html, pageSHA string) ([]domain.Candidate, error) {
	page, err := url.Parse(source.SeedURL)
	if err != nil || page.Scheme == "" || page.Hostname() == "" {
		return nil, fmt.Errorf("invalid seed URL: %q", source.SeedURL)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{normalizeHost(page.Hostname()): true}
	for _, host := range source.AllowedArtifactHosts {
		allowed[normalizeHost(host)] = true
	}
	seen := make(map[string]bool)
	items := make([]domain.Candidate, 0)
	doc.Find("a[href]").Each(func(_ int, selection *goquery.Selection) {
		href, ok := selection.Attr("href")
		if !ok {
			return
		}
		artifact, err := page.Parse(strings.TrimSpace(href))
		if err != nil || !isHTTPURL(artifact) || !allowed[normalizeHost(artifact.Hostname())] || !isArtifact(artifact) {
			return
		}
		title := strings.TrimSpace(selection.Text())
		classificationText := title + " " + containerText(selection) + " " + artifact.Path
		if !hasFinancialStatementToken(classificationText) {
			return
		}
		inferredPeriodEnd := extractDate(normalizeText(classificationText))
		if inferredPeriodEnd != nil && !withinWindow(*inferredPeriodEnd, window) {
			return
		}
		artifactURL := artifact.String()
		if seen[artifactURL] {
			return
		}
		seen[artifactURL] = true
		items = append(items, domain.Candidate{
			SourceID: source.ID, IssuerID: issuer.ID,
			LandingURL: source.SeedURL, ArtifactURL: artifactURL,
			OriginalTitle: title, Metadata: map[string]any{
				"candidate_key": candidateID(source.ID, artifactURL),
				"page_sha256":   pageSHA,
			},
		})
		if publishedAt := explicitPublishedAt(selection); publishedAt != nil {
			items[len(items)-1].PublishedAt = publishedAt
		}
		if inferredPeriodEnd != nil {
			items[len(items)-1].Metadata["inferred_period_end"] = inferredPeriodEnd.Format("2006-01-02")
		}
	})
	sort.Slice(items, func(i, j int) bool { return items[i].ArtifactURL < items[j].ArtifactURL })
	return items, nil
}

func explicitPublishedAt(selection *goquery.Selection) *time.Time {
	values := make([]string, 0, 3)
	for _, attr := range []string{"data-published-at", "data-publication-date"} {
		if value, ok := selection.Attr(attr); ok {
			values = append(values, value)
		}
	}
	selection.AddSelection(selection.Parents()).Each(func(_ int, item *goquery.Selection) {
		if value, ok := item.Attr("datetime"); ok {
			values = append(values, value)
		}
		for _, attr := range []string{"data-published-at", "data-publication-date"} {
			if value, ok := item.Attr(attr); ok {
				values = append(values, value)
			}
		}
	})
	selection.Parents().Find("[datetime], [data-published-at], [data-publication-date]").Each(func(_ int, item *goquery.Selection) {
		if value, ok := item.Attr("datetime"); ok {
			values = append(values, value)
		}
		for _, attr := range []string{"data-published-at", "data-publication-date"} {
			if value, ok := item.Attr(attr); ok {
				values = append(values, value)
			}
		}
	})
	for _, value := range values {
		if parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value)); err == nil {
			parsed = parsed.UTC()
			return &parsed
		}
	}
	return nil
}

func fetchCandidate(ctx context.Context, fetcher Fetcher, candidate domain.Candidate) (adapters.FetchedDocument, error) {
	if fetcher == nil {
		return adapters.FetchedDocument{}, errors.New("nil fetcher")
	}
	response, err := fetcher.Get(ctx, candidate.ArtifactURL)
	if err != nil {
		return adapters.FetchedDocument{}, err
	}
	return adapters.FetchedDocument{Candidate: candidate, Body: response.Body, FinalURL: response.FinalURL, StatusCode: response.StatusCode, Headers: response.Headers}, nil
}

func normalizeHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}
func validateHTTPURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !isHTTPURL(u) {
		return nil, fmt.Errorf("invalid HTTP URL: %q", rawURL)
	}
	return u, nil
}
func isHTTPURL(u *url.URL) bool {
	return u != nil && (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && u.Hostname() != "" && u.User == nil
}
func isArtifact(u *url.URL) bool {
	path := strings.ToLower(u.Path)
	return strings.HasSuffix(path, ".pdf") || strings.HasSuffix(path, ".zip")
}
func hasFinancialStatementToken(value string) bool {
	tokens := strings.Fields(normalizeText(value))
	return hasToken(tokens, "bctc") || hasSequence(tokens, []string{"bao", "cao", "tai", "chinh"}) || hasSequence(tokens, []string{"financial", "statement"}) || hasSequence(tokens, []string{"financial", "statements"})
}

// HasFinancialStatementToken applies the bounded title/container semantics used by adapters.
func HasFinancialStatementToken(value string) bool { return hasFinancialStatementToken(value) }
func hasToken(tokens []string, wanted string) bool {
	for _, token := range tokens {
		if token == wanted {
			return true
		}
	}
	return false
}
func hasSequence(tokens, wanted []string) bool {
	for i := 0; i+len(wanted) <= len(tokens); i++ {
		match := true
		for j := range wanted {
			if tokens[i+j] != wanted[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
func containerText(selection *goquery.Selection) string {
	container := selection.ParentsFiltered("li, tr, td, article, section, div").First()
	if container.Length() == 0 {
		return ""
	}
	return strings.TrimSpace(container.Text())
}
func normalizeText(value string) string {
	value = strings.ToLower(norm.NFD.String(value))
	var b strings.Builder
	for _, r := range value {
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

var datePatterns = []*regexp.Regexp{regexp.MustCompile(`(?i)(\d{1,2})[/-](\d{1,2})[/-](\d{4})`), regexp.MustCompile(`(?i)\b(?:q([1-4])|quy\s*([1-4])|quarter\s*([1-4]))[^0-9]*(20\d{2})\b`), regexp.MustCompile(`(?:^|[^0-9])(20\d{2})(?:[^0-9]|$)`)}

func extractDate(value string) *time.Time {
	for i, pattern := range datePatterns {
		m := pattern.FindStringSubmatch(value)
		if len(m) == 0 {
			continue
		}
		var date time.Time
		if i == 0 {
			date, _ = time.Parse("2/1/2006", m[1]+"/"+m[2]+"/"+m[3])
		} else if i == 1 {
			quarter := 0
			for _, value := range m[1:4] {
				if value != "" {
					fmt.Sscanf(value, "%d", &quarter)
					break
				}
			}
			year := 0
			fmt.Sscanf(m[4], "%d", &year)
			month := time.Month(quarter * 3)
			day := 31
			if month == time.June || month == time.September {
				day = 30
			}
			date = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		} else {
			year := 0
			fmt.Sscanf(m[len(m)-1], "%d", &year)
			date = time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC)
		}
		if !date.IsZero() {
			return &date
		}
	}
	return nil
}
func withinWindow(date time.Time, window adapters.DateWindow) bool {
	return !date.Before(window.From) && !date.After(window.To)
}
func candidateID(sourceID, artifactURL string) string {
	sum := sha256.Sum256([]byte(sourceID + "\n" + artifactURL))
	return hex.EncodeToString(sum[:])
}
