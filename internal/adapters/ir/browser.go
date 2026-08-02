package ir

import (
	"context"
	"errors"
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
}

func NewBrowserAdapter(renderer Renderer, fetcher Fetcher) *BrowserAdapter {
	return &BrowserAdapter{renderer: renderer, fetcher: fetcher}
}
func (a *BrowserAdapter) Discover(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) ([]domain.Candidate, error) {
	if a == nil || a.renderer == nil {
		return nil, errors.New("nil renderer")
	}
	html, err := a.renderer.HTML(ctx, source.SeedURL)
	if err != nil {
		return nil, err
	}
	return discoverLinks(source, issuer, window, html, "")
}
func (a *BrowserAdapter) Fetch(ctx context.Context, candidate domain.Candidate) (adapters.FetchedDocument, error) {
	return fetchCandidate(ctx, a.fetcher, candidate)
}
