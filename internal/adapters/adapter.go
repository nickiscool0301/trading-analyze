package adapters

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"trading-analyze/internal/domain"
)

var ErrAccessBlocked = errors.New("source access blocked")

type ErrSourceDrift struct {
	Fingerprint      string
	HTMLBytes        int
	FingerprintError string
	Reason           string
}

func (e *ErrSourceDrift) Error() string {
	return fmt.Sprintf("source drift: %s (html_sha256=%s html_bytes=%d fingerprint_error=%s)", e.Reason, e.Fingerprint, e.HTMLBytes, e.FingerprintError)
}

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
	Fetch(context.Context, domain.Source, domain.Candidate) (FetchedDocument, error)
}
