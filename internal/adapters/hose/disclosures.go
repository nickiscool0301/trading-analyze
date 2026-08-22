package hose

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	if a == nil {
		return nil, errors.New("nil disclosure adapter")
	}
	seed, err := validateURL(source.SeedURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(issuer.Ticker) == "" {
		return nil, errors.New("issuer ticker is required")
	}
	if isOfficialHOSE(seed) {
		if a.fetcher == nil {
			return nil, errors.New("nil fetcher")
		}
		return a.discoverCurrentAPI(ctx, source, issuer, window)
	}
	if a.browser == nil {
		return nil, errors.New("nil disclosure browser")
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
		if normalizeTicker(record.Ticker) != normalizeTicker(issuer.Ticker) || !withinWindow(record.Date, window) || !isFinancialReportTitle(record.Title) {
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

const (
	listingAPIBase = "https://api.hsx.vn/l/api/v1/1"
	newsAPIBase    = "https://api.hsx.vn/n/api/v1/1"
	mediaAPIBase   = "https://api.hsx.vn/m/api/v1/1"
	staticFileBase = "https://staticfile.hsx.vn/"
)

type apiEnvelope[T any] struct {
	Success bool `json:"success"`
	Data    T    `json:"data"`
}

type securityLookupData struct {
	List []struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
	} `json:"list"`
}

type newsListData struct {
	List   []hoseNews `json:"list"`
	Paging struct {
		TotalPages int `json:"totalPages"`
	} `json:"paging"`
}

type hoseNews struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	PostedDate int64  `json:"postedDate"`
}

type mediaListData struct {
	List []hoseMedia `json:"list"`
}

type hoseMedia struct {
	FileName string `json:"fileName"`
	FileType string `json:"fileType"`
	FilePath string `json:"filePath"`
}

func isOfficialHOSE(seed *url.URL) bool {
	host := normalizeHost(seed.Hostname())
	return host == "hsx.vn" || host == "www.hsx.vn"
}

func (a *DisclosureAdapter) discoverCurrentAPI(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) ([]domain.Candidate, error) {
	securityID, err := a.lookupSecurityID(ctx, issuer.Ticker)
	if err != nil {
		return nil, err
	}
	news, err := a.listNews(ctx, securityID, window)
	if err != nil {
		return nil, err
	}
	allowed := allowedHosts(source)
	seen := make(map[string]bool)
	items := make([]domain.Candidate, 0)
	for _, entry := range news {
		if !isFinancialReportTitle(entry.Title) {
			continue
		}
		publishedAt := time.Unix(entry.PostedDate, 0).UTC()
		if !withinWindow(publishedAt, window) {
			continue
		}
		media, err := a.listMedia(ctx, entry.ID)
		if err != nil {
			return nil, err
		}
		for _, attachment := range media {
			artifactURL, artifact, ok := staticArtifactURL(attachment)
			if !ok || !allowed[normalizeHost(artifact.Hostname())] || seen[artifactURL] {
				continue
			}
			seen[artifactURL] = true
			items = append(items, domain.Candidate{
				SourceID: source.ID, IssuerID: issuer.ID, PublishedAt: &publishedAt,
				LandingURL: source.SeedURL, ArtifactURL: artifactURL, OriginalTitle: entry.Title,
				Metadata: map[string]any{"published_at": publishedAt.Format(time.RFC3339), "news_id": entry.ID},
			})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ArtifactURL < items[j].ArtifactURL })
	return items, nil
}

func isFinancialReportTitle(title string) bool {
	normalized := strings.ToLower(strings.Join(strings.Fields(title), " "))
	if !ir.HasFinancialStatementToken(normalized) {
		return false
	}
	return !containsAny(normalized,
		"giai trinh", "giải trình", "hop dong kiem toan", "hợp đồng kiểm toán",
		"audit contract", "nhac nho", "nhắc nhở", "delay notice", "cham nop", "chậm nộp",
	)
}

func containsAny(value string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(value, term) {
			return true
		}
	}
	return false
}

func (a *DisclosureAdapter) lookupSecurityID(ctx context.Context, ticker string) (int64, error) {
	var data securityLookupData
	if err := a.getAPIJSON(ctx, listingAPIBase+"/securities/stock?"+url.Values{"code": []string{normalizeTicker(ticker)}}.Encode(), &data); err != nil {
		return 0, fmt.Errorf("lookup HOSE security %s: %w", ticker, err)
	}
	for _, security := range data.List {
		if security.ID > 0 && normalizeTicker(security.Code) == normalizeTicker(ticker) {
			return security.ID, nil
		}
	}
	return 0, fmt.Errorf("HOSE security not found for ticker %s", ticker)
}

func (a *DisclosureAdapter) listNews(ctx context.Context, securityID int64, window adapters.DateWindow) ([]hoseNews, error) {
	news := make([]hoseNews, 0)
	for page := 1; ; page++ {
		// HOSE currently rejects page sizes above 20 for issuer disclosures.
		query := url.Values{"pageIndex": []string{fmt.Sprint(page)}, "pageSize": []string{"20"}, "startDate": []string{calendarDateUTC(window.From).Format("2006-01-02")}, "endDate": []string{calendarDateUTC(window.To).Format("2006-01-02")}}
		var data newsListData
		endpoint := fmt.Sprintf("%s/news/securities/%d/1?%s", newsAPIBase, securityID, query.Encode())
		if err := a.getAPIJSON(ctx, endpoint, &data); err != nil {
			return nil, fmt.Errorf("list HOSE disclosures for security %d: %w", securityID, err)
		}
		news = append(news, data.List...)
		if data.Paging.TotalPages <= page || len(data.List) == 0 {
			return news, nil
		}
	}
}

func (a *DisclosureAdapter) listMedia(ctx context.Context, newsID int64) ([]hoseMedia, error) {
	var data mediaListData
	endpoint := fmt.Sprintf("%s/mediafiles/1/%d?pageIndex=1&pageSize=100&year=0", mediaAPIBase, newsID)
	if err := a.getAPIJSON(ctx, endpoint, &data); err != nil {
		return nil, fmt.Errorf("list HOSE media for news %d: %w", newsID, err)
	}
	return data.List, nil
}

func (a *DisclosureAdapter) getAPIJSON(ctx context.Context, endpoint string, out any) error {
	response, err := a.fetcher.Get(fetch.WithAllowedHosts(ctx, []string{"api.hsx.vn"}), endpoint)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("unexpected HTTP status %d", response.StatusCode)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	var envelope apiEnvelope[json.RawMessage]
	if err := json.Unmarshal(body, &envelope); err != nil {
		return err
	}
	if !envelope.Success {
		return errors.New("HOSE API returned an unsuccessful response")
	}
	return json.Unmarshal(envelope.Data, out)
}

func staticArtifactURL(media hoseMedia) (string, *url.URL, bool) {
	if !strings.EqualFold(strings.TrimSpace(media.FileType), ".pdf") {
		return "", nil, false
	}
	path := strings.TrimPrefix(strings.TrimSpace(media.FilePath), "~/")
	if path == "" || strings.HasPrefix(path, "/") {
		return "", nil, false
	}
	base, _ := url.Parse(staticFileBase)
	base.Path += path
	return base.String(), base, true
}

func allowedHosts(source domain.Source) map[string]bool {
	seed, _ := validateURL(source.SeedURL)
	allowed := map[string]bool{normalizeHost(seed.Hostname()): true}
	for _, host := range source.AllowedArtifactHosts {
		allowed[normalizeHost(host)] = true
	}
	return allowed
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
