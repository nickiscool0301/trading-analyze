package acb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/logging"
)

const (
	apiURL      = "https://acb.com.vn/api/front/v1/posts"
	categoryID  = "957"
	maxAPIPages = 10
)

type Fetcher interface {
	Get(context.Context, string) (fetch.Response, error)
}

type Adapter struct {
	fetcher Fetcher
	logger  *slog.Logger
}

func NewAdapter(fetcher Fetcher, logger *slog.Logger) *Adapter {
	return &Adapter{fetcher: fetcher, logger: logger}
}

type apiResponse struct {
	Data []post `json:"data"`
	Meta struct {
		LastPage int `json:"last_page"`
	} `json:"meta"`
}

type post struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	CreatedAt     string `json:"created_at"`
	FeaturedImage struct {
		Path string `json:"path"`
	} `json:"featured_image"`
}

func (a *Adapter) Discover(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) (items []domain.Candidate, err error) {
	if a == nil || a.fetcher == nil {
		return nil, errors.New("nil fetcher")
	}
	logger := logging.Logger(logging.WithIDs(ctx, logging.IDs{SourceID: source.ID, IssuerID: issuer.ID}), a.logger).With("adapter_kind", string(domain.AdapterACBAPI))
	logger.Info("adapter discover started")
	defer func() {
		if err != nil {
			logger.Error("adapter discover failed", "error", err)
		} else {
			logger.Info("adapter discover completed", "candidate_count", len(items))
		}
	}()

	seen := map[string]bool{}
	for page := 1; page <= maxAPIPages; page++ {
		endpoint := apiURL + "?" + url.Values{
			"search[categories.category_id:in]": []string{categoryID},
			"search[is_active:in]":              []string{"1"},
			"search_type":                       []string{"and"},
			"page":                              []string{fmt.Sprint(page)},
			"limit":                             []string{"all"},
		}.Encode()
		response, fetchErr := a.fetcher.Get(fetch.WithSourceHosts(ctx, source.SeedURL, source.AllowedArtifactHosts), endpoint)
		if fetchErr != nil {
			return nil, fetchErr
		}
		if response.Body == nil {
			return nil, errors.New("ACB API response has nil body")
		}
		body, readErr := io.ReadAll(response.Body)
		closeErr := response.Body.Close()
		if readErr != nil || closeErr != nil {
			return nil, errors.Join(readErr, closeErr)
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return nil, fmt.Errorf("ACB API returned HTTP %d", response.StatusCode)
		}
		var payload apiResponse
		if decodeErr := json.Unmarshal(body, &payload); decodeErr != nil {
			return nil, fmt.Errorf("decode ACB API response: %w", decodeErr)
		}
		for _, report := range payload.Data {
			publishedAt, parseErr := time.Parse(time.RFC3339Nano, report.CreatedAt)
			if parseErr != nil || publishedAt.Before(window.From) || publishedAt.After(window.To) || excludedTitle(report.Title) {
				continue
			}
			artifact, parseErr := url.Parse(strings.TrimSpace(report.FeaturedImage.Path))
			if parseErr != nil || !isPDF(artifact) || !allowedArtifact(artifact, source) || seen[artifact.String()] {
				continue
			}
			seen[artifact.String()] = true
			publishedAt = publishedAt.UTC()
			items = append(items, domain.Candidate{
				SourceID: source.ID, IssuerID: issuer.ID, PublishedAt: &publishedAt,
				LandingURL: source.SeedURL, ArtifactURL: artifact.String(), OriginalTitle: report.Title,
				Metadata: map[string]any{"api_post_id": report.ID, "api_url": endpoint},
			})
		}
		if payload.Meta.LastPage <= page || len(payload.Data) == 0 {
			break
		}
	}
	return items, nil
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
	normalized := normalize(title)
	return strings.Contains(normalized, "giai trinh") || strings.Contains(normalized, "explanation")
}

func normalize(value string) string {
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

func isPDF(value *url.URL) bool {
	return value != nil && strings.EqualFold(value.Scheme, "https") && value.Hostname() != "" && strings.HasSuffix(strings.ToLower(value.Path), ".pdf")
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
