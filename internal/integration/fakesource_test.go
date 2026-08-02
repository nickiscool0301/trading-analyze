package integration

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"testing"
)

type FixturePublication struct {
	Title string
	Path  string
	Bytes []byte
}

type FixtureSource struct {
	Server *httptest.Server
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
		if publication, ok := byPath[r.URL.Path]; ok {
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
	return FixtureSource{Server: server}
}
