package ir

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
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
)

type Fetcher interface {
	Get(context.Context, string) (fetch.Response, error)
}

type HTMLAdapter struct{ fetcher Fetcher }

func NewHTMLAdapter(fetcher Fetcher) *HTMLAdapter { return &HTMLAdapter{fetcher: fetcher} }

func (a *HTMLAdapter) Discover(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) ([]domain.Candidate, error) {
	if a == nil || a.fetcher == nil {
		return nil, errors.New("nil fetcher")
	}
	response, err := a.fetcher.Get(ctx, source.SeedURL)
	if err != nil {
		return nil, err
	}
	if response.Body == nil {
		return nil, errors.New("fetch response has nil body")
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	return discoverLinks(source, issuer, window, string(body), hex.EncodeToString(sum[:]))
}

func (a *HTMLAdapter) Fetch(ctx context.Context, candidate domain.Candidate) (adapters.FetchedDocument, error) {
	return fetchCandidate(ctx, a.fetcher, candidate)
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
		if err != nil || artifact.Scheme == "" || artifact.Hostname() == "" || !allowed[normalizeHost(artifact.Hostname())] || !isArtifact(artifact) {
			return
		}
		title := strings.TrimSpace(selection.Text())
		if !hasFinancialStatementToken(title + " " + artifact.Path) {
			return
		}
		published := extractDate(title + " " + artifact.Path)
		if published != nil && !withinWindow(*published, window) {
			return
		}
		artifactURL := artifact.String()
		if seen[artifactURL] {
			return
		}
		seen[artifactURL] = true
		items = append(items, domain.Candidate{
			ID: candidateID(source.ID, artifactURL), SourceID: source.ID, IssuerID: issuer.ID,
			PublishedAt: published, LandingURL: source.SeedURL, ArtifactURL: artifactURL,
			OriginalTitle: title, Metadata: map[string]any{"page_sha256": pageSHA},
		})
	})
	sort.Slice(items, func(i, j int) bool { return items[i].ArtifactURL < items[j].ArtifactURL })
	return items, nil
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
func isArtifact(u *url.URL) bool {
	path := strings.ToLower(u.Path)
	return strings.HasSuffix(path, ".pdf") || strings.HasSuffix(path, ".zip")
}
func hasFinancialStatementToken(value string) bool {
	value = normalizeText(value)
	return strings.Contains(value, "bctc") || strings.Contains(value, "bao cao tai chinh") || strings.Contains(value, "financial statement")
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

var datePatterns = []*regexp.Regexp{regexp.MustCompile(`(?i)(\d{1,2})[/-](\d{1,2})[/-](\d{4})`), regexp.MustCompile(`(?i)(?:q[1-4]|quy\s*[1-4]|quarter\s*[1-4])[^0-9]*(\d{4})`), regexp.MustCompile(`(?:^|[^0-9])(20\d{2})(?:[^0-9]|$)`)}

func extractDate(value string) *time.Time {
	for i, pattern := range datePatterns {
		m := pattern.FindStringSubmatch(value)
		if len(m) == 0 {
			continue
		}
		var date time.Time
		if i == 0 {
			date, _ = time.Parse("2/1/2006", m[1]+"/"+m[2]+"/"+m[3])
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
