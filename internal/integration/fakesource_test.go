package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
)

type FixturePublication struct {
	Title      string
	Path       string
	Bytes      []byte
	StatusCode int
}

type FixtureSource struct {
	Server       *httptest.Server
	Publications []FixturePublication
}

func StartFirstPartyFixtureServer(t *testing.T, publications []FixturePublication) FixtureSource {
	t.Helper()
	byPath := make(map[string]FixturePublication, len(publications))
	for _, publication := range publications {
		if publication.Path == "" || len(publication.Bytes) == 0 {
			t.Fatalf("invalid fixture publication: %+v", publication)
		}
		byPath[publication.Path] = publication
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "User-agent: *\nAllow: /\n")
			return
		}
		if publication, ok := byPath[r.URL.Path]; ok {
			if publication.StatusCode != 0 && publication.StatusCode != http.StatusOK {
				http.Error(w, http.StatusText(publication.StatusCode), publication.StatusCode)
				return
			}
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write(publication.Bytes)
			return
		}
		if r.URL.Path != "/reports" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		for _, publication := range publications {
			_, _ = fmt.Fprintf(w, `<a href=%q>%s</a>`, publication.Path, html.EscapeString(publication.Title))
		}
	}))
	t.Cleanup(server.Close)
	return FixtureSource{Server: server, Publications: publications}
}

type fixtureDisclosureBrowser struct {
	Publications []FixturePublication
	Err          error
}

func (b fixtureDisclosureBrowser) Search(context.Context, string, string, adapters.DateWindow, *regexp.Regexp) ([][]byte, error) {
	if b.Err != nil {
		return nil, b.Err
	}
	rows := make([]map[string]string, 0, len(b.Publications))
	for _, publication := range b.Publications {
		rows = append(rows, map[string]string{"symbol": "HPG", "title": publication.Title, "date": time.Date(2025, 3, 31, 0, 0, 0, 0, time.UTC).Format(time.RFC3339), "url": publication.Path})
	}
	body, err := json.Marshal(rows)
	return [][]byte{body}, err
}
