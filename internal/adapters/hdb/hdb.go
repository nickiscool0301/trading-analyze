package hdb

import (
	"context"
	"crypto/aes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/logging"
)

const (
	apiURL = "https://hdbank.com.vn/api/investors/thong-tin-nha-dau-tu/bao-cao-tai-chinh"
	key    = "Z9GRKIgYKH2CUdqfas858Q=="
)

type Fetcher interface {
	Get(context.Context, string) (fetch.Response, error)
}

type headerFetcher interface {
	GetWithHeaders(context.Context, string, http.Header) (fetch.Response, error)
}

type Adapter struct {
	fetcher Fetcher
	logger  *slog.Logger
}

func NewAdapter(fetcher Fetcher, logger *slog.Logger) *Adapter {
	return &Adapter{fetcher: fetcher, logger: logger}
}

type apiResponse struct {
	MenuList []menu `json:"menuList"`
}

type menu struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Content string `json:"content"`
}

type reportLink struct {
	URL   string
	Title string
}

var datePattern = regexp.MustCompile(`(?i)ngày\s+(\d{1,2})/(\d{1,2})/(\d{4})`)

func (a *Adapter) Discover(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) (items []domain.Candidate, err error) {
	if a == nil || a.fetcher == nil {
		return nil, errors.New("nil fetcher")
	}
	logger := logging.Logger(logging.WithIDs(ctx, logging.IDs{SourceID: source.ID, IssuerID: issuer.ID}), a.logger).With("adapter_kind", string(domain.AdapterHDBAPI))
	logger.Info("adapter discover started")
	defer func() {
		if err != nil {
			logger.Error("adapter discover failed", "error", err)
		} else {
			logger.Info("adapter discover completed", "candidate_count", len(items))
		}
	}()

	requestCtx := fetch.WithSourceHosts(ctx, source.SeedURL, source.AllowedArtifactHosts)
	var response fetch.Response
	if headerClient, ok := a.fetcher.(headerFetcher); ok {
		response, err = headerClient.GetWithHeaders(requestCtx, apiURL, http.Header{"Local": []string{"vi"}})
	} else {
		response, err = a.fetcher.Get(requestCtx, apiURL+"?local=vi")
	}
	if err != nil {
		return nil, err
	}
	if response.Body == nil {
		return nil, errors.New("HDB API response has nil body")
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil {
		return nil, errors.Join(readErr, closeErr)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("HDB API returned HTTP %d", response.StatusCode)
	}
	plain, err := decrypt(body)
	if err != nil {
		return nil, fmt.Errorf("decrypt HDB API response: %w", err)
	}
	var payload apiResponse
	if err := json.Unmarshal(plain, &payload); err != nil {
		return nil, fmt.Errorf("decode HDB API response: %w", err)
	}
	seen := map[string]bool{}
	for _, section := range payload.MenuList {
		for _, report := range parseReports(section.Content) {
			publishedAt, ok := parseDate(report.date)
			if !ok || publishedAt.Before(window.From) || publishedAt.After(window.To) {
				continue
			}
			artifact, parseErr := url.Parse(report.link.URL)
			if parseErr != nil || !isPDF(artifact) || !allowedArtifact(artifact, source) || seen[artifact.String()] || excludedTitle(report.link.Title) {
				continue
			}
			seen[artifact.String()] = true
			items = append(items, domain.Candidate{
				SourceID: source.ID, IssuerID: issuer.ID, PublishedAt: &publishedAt,
				LandingURL: source.SeedURL, ArtifactURL: artifact.String(), OriginalTitle: report.link.Title,
				Metadata: map[string]any{"api_url": apiURL, "section_id": section.ID, "section_name": section.Name},
			})
		}
	}
	return items, nil
}

type datedReport struct {
	link reportLink
	date string
}

func parseReports(content string) []datedReport {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(content))
	if err != nil {
		return nil
	}
	var pending []reportLink
	var reports []datedReport
	doc.Find("p").Each(func(_ int, selection *goquery.Selection) {
		if anchor := selection.Find("a").First(); anchor.Length() > 0 {
			href, ok := anchor.Attr("href")
			if ok {
				pending = append(pending, reportLink{URL: strings.TrimSpace(href), Title: strings.TrimSpace(anchor.Text())})
			}
			return
		}
		text := strings.Join(strings.Fields(selection.Text()), " ")
		if !datePattern.MatchString(text) {
			return
		}
		for _, link := range pending {
			reports = append(reports, datedReport{link: link, date: text})
		}
		pending = nil
	})
	return reports
}

func parseDate(value string) (time.Time, bool) {
	match := datePattern.FindStringSubmatch(value)
	if len(match) != 4 {
		return time.Time{}, false
	}
	parsed, err := time.Parse("02/01/2006", fmt.Sprintf("%02s/%02s/%s", match[1], match[2], match[3]))
	return parsed.UTC(), err == nil
}

func decrypt(body []byte) ([]byte, error) {
	encoded := strings.TrimSpace(string(body))
	ciphertext, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return nil, err
	}
	if len(ciphertext) == 0 || len(ciphertext)%block.BlockSize() != 0 {
		return nil, errors.New("invalid AES ciphertext length")
	}
	plaintext := make([]byte, len(ciphertext))
	for offset := 0; offset < len(ciphertext); offset += block.BlockSize() {
		block.Decrypt(plaintext[offset:], ciphertext[offset:])
	}
	padding := int(plaintext[len(plaintext)-1])
	if padding == 0 || padding > block.BlockSize() || padding > len(plaintext) {
		return nil, errors.New("invalid PKCS#7 padding")
	}
	for _, value := range plaintext[len(plaintext)-padding:] {
		if int(value) != padding {
			return nil, errors.New("invalid PKCS#7 padding")
		}
	}
	return plaintext[:len(plaintext)-padding], nil
}

func (a *Adapter) Fetch(ctx context.Context, source domain.Source, candidate domain.Candidate) (adapters.FetchedDocument, error) {
	if a == nil || a.fetcher == nil {
		return adapters.FetchedDocument{}, errors.New("nil fetcher")
	}
	response, err := a.fetcher.Get(fetch.WithSourceHosts(ctx, source.SeedURL, source.AllowedArtifactHosts), candidate.ArtifactURL)
	if err != nil {
		return adapters.FetchedDocument{}, err
	}
	return adapters.FetchedDocument{Candidate: candidate, Body: response.Body, FinalURL: response.FinalURL, StatusCode: response.StatusCode, Headers: response.Headers}, nil
}

func excludedTitle(title string) bool {
	return strings.Contains(strings.ToLower(title), "giải trình") || strings.Contains(strings.ToLower(title), "giai trinh")
}

func isPDF(value *url.URL) bool {
	return value != nil && strings.EqualFold(value.Scheme, "https") && strings.HasSuffix(strings.ToLower(value.Path), ".pdf")
}

func allowedArtifact(value *url.URL, source domain.Source) bool {
	host := strings.TrimSuffix(strings.ToLower(value.Hostname()), ".")
	for _, allowed := range source.AllowedArtifactHosts {
		if host == strings.TrimSuffix(strings.ToLower(strings.TrimSpace(allowed)), ".") {
			return true
		}
	}
	return false
}
