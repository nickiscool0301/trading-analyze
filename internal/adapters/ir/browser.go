package ir

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"regexp"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
)

type Renderer interface {
	HTML(context.Context, string) (string, error)
	CaptureJSON(context.Context, string, *regexp.Regexp) ([][]byte, error)
}

type BrowserAdapter struct {
	renderer Renderer
	fetcher  Fetcher
	logger   *slog.Logger
}

func NewBrowserAdapter(renderer Renderer, fetcher Fetcher, loggers ...*slog.Logger) *BrowserAdapter {
	var logger *slog.Logger
	if len(loggers) > 0 {
		logger = loggers[0]
	}
	return &BrowserAdapter{renderer: renderer, fetcher: fetcher, logger: logger}
}
func (a *BrowserAdapter) Discover(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) ([]domain.Candidate, error) {
	if a == nil || a.renderer == nil {
		return nil, errors.New("nil renderer")
	}
	if _, err := validateHTTPURL(source.SeedURL); err != nil {
		return nil, err
	}
	html, err := a.renderer.HTML(ctx, source.SeedURL)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(html))
	return discoverLinks(source, issuer, window, html, hex.EncodeToString(sum[:]))
}
func (a *BrowserAdapter) Fetch(ctx context.Context, candidate domain.Candidate) (adapters.FetchedDocument, error) {
	return fetchCandidate(ctx, a.fetcher, candidate)
}
