package adapters

import (
	"context"
	"io"
	"net/http"
	"time"

	"trading-analyze/internal/domain"
)

type DateWindow struct {
	From time.Time
	To   time.Time
}

type FetchedDocument struct {
	Candidate  domain.Candidate
	Body       io.ReadCloser
	FinalURL   string
	StatusCode int
	Headers    http.Header
}

type SourceAdapter interface {
	Discover(context.Context, domain.Source, domain.Issuer, DateWindow) ([]domain.Candidate, error)
	Fetch(context.Context, domain.Candidate) (FetchedDocument, error)
}
