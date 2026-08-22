package ir

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/logging"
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
func (a *BrowserAdapter) Discover(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) (items []domain.Candidate, err error) {
	discoveryCtx, cancel := context.WithTimeout(ctx, maxIRDiscoveryDuration)
	defer cancel()
	ctx = discoveryCtx
	var adapterLogger *slog.Logger
	if a != nil {
		adapterLogger = a.logger
	}
	logger := logging.Logger(logging.WithIDs(ctx, logging.IDs{SourceID: source.ID, IssuerID: issuer.ID}), adapterLogger).With("adapter_kind", string(domain.AdapterBrowser))
	logger.Info("adapter discover started")
	defer func() {
		if err != nil {
			logger.Error("adapter discover failed", "error", err)
		} else {
			logger.Info("adapter discover completed", "candidate_count", len(items))
		}
	}()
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
	items, err = discoverPage(source, issuer, window, []byte(html))
	if err != nil {
		return nil, err
	}
	if len(items) == 0 && blockedPage([]byte(html)) {
		return nil, fmt.Errorf("%w: challenge or CAPTCHA page", adapters.ErrAccessBlocked)
	}
	seenPages := map[string]bool{source.SeedURL: true}
	queuedPages := map[string]bool{source.SeedURL: true}
	pageURLs := appendUniqueURLs(nil, paginationLinks(source.SeedURL, []byte(html)), queuedPages)
	landingURLs := appendUniqueURLs(nil, reportPageLinks(source.SeedURL, []byte(html)), queuedPages)
	for page := 0; page < maxIRPaginationPages-1 && len(pageURLs) > 0; page++ {
		pageURL := pageURLs[0]
		pageURLs = pageURLs[1:]
		if seenPages[pageURL] {
			continue
		}
		seenPages[pageURL] = true
		pageHTML, renderErr := a.renderer.HTML(ctx, pageURL)
		if renderErr != nil {
			return nil, renderErr
		}
		pageItems, discoverErr := discoverPageAt(source, issuer, window, pageURL, []byte(pageHTML))
		if discoverErr != nil {
			return nil, discoverErr
		}
		items = appendUniqueCandidates(items, pageItems)
		pageURLs = appendUniqueURLs(pageURLs, paginationLinks(pageURL, []byte(pageHTML)), queuedPages)
		landingURLs = appendUniqueURLs(landingURLs, reportPageLinks(pageURL, []byte(pageHTML)), queuedPages)
	}
	for page := 0; page < maxIRLandingPages && len(landingURLs) > 0; page++ {
		pageURL := landingURLs[0]
		landingURLs = landingURLs[1:]
		if seenPages[pageURL] {
			continue
		}
		seenPages[pageURL] = true
		pageHTML, renderErr := a.renderer.HTML(ctx, pageURL)
		if renderErr != nil {
			return nil, renderErr
		}
		pageItems, discoverErr := discoverPageAt(source, issuer, window, pageURL, []byte(pageHTML))
		if discoverErr != nil {
			return nil, discoverErr
		}
		items = appendUniqueCandidates(items, pageItems)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ArtifactURL < items[j].ArtifactURL })
	return items, nil
}
func (a *BrowserAdapter) Fetch(ctx context.Context, source domain.Source, candidate domain.Candidate) (adapters.FetchedDocument, error) {
	return fetchCandidate(fetch.WithSourceHosts(ctx, source.SeedURL, source.AllowedArtifactHosts), a.fetcher, candidate)
}
