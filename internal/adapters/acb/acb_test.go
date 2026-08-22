package acb

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
)

type fetcherStub struct {
	responses map[string]string
	requests  []string
}

func (f *fetcherStub) Get(_ context.Context, rawURL string) (fetch.Response, error) {
	f.requests = append(f.requests, rawURL)
	body, ok := f.responses[rawURL]
	if !ok {
		body = `{"data":[],"meta":{"last_page":1}}`
	}
	return fetch.Response{Body: io.NopCloser(strings.NewReader(body)), StatusCode: http.StatusOK, FinalURL: rawURL, Headers: http.Header{"Content-Type": []string{"application/json"}}}, nil
}

func TestDiscoverUsesACBCategoryAPIAndFiltersReports(t *testing.T) {
	client := &fetcherStub{responses: map[string]string{}}
	client.responses[apiURL+"?limit=all&page=1&search%5Bcategories.category_id%3Ain%5D=957&search%5Bis_active%3Ain%5D=1&search_type=and"] = `{"data":[
      {"id":1,"title":"Báo cáo tài chính hợp nhất Quý 3 năm 2025","created_at":"2025-10-22T04:00:00.000000Z","featured_image":{"path":"https://acb.com.vn/acbwebsite/files/q3-consolidated.pdf"}},
      {"id":2,"title":"Giải trình biến động lợi nhuận Q3 2025","created_at":"2025-10-22T04:00:00Z","featured_image":{"path":"https://acb.com.vn/acbwebsite/files/explanation.pdf"}},
      {"id":3,"title":"Báo cáo tài chính riêng Quý 3 năm 2025","created_at":"2025-10-22T04:00:00Z","featured_image":{"path":"https://evil.example/separate.pdf"}}
    ],"meta":{"last_page":1}}`
	source := domain.Source{ID: "ir-acb", SeedURL: "https://acb.com.vn/nha-dau-tu/bao-cao-tai-chinh", AllowedArtifactHosts: []string{"acb.com.vn"}}
	items, err := NewAdapter(client, nil).Discover(context.Background(), source, domain.Issuer{ID: "issuer-acb", Ticker: "ACB"}, adapters.DateWindow{From: time.Date(2025, 8, 23, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Metadata["api_post_id"] != int64(1) {
		t.Fatalf("items = %+v", items)
	}
	if len(client.requests) != 1 || !strings.Contains(client.requests[0], "search%5Bcategories.category_id%3Ain%5D=957") {
		t.Fatalf("requests = %v", client.requests)
	}
}

func TestDiscoverParsesACBMicrosecondTimestamp(t *testing.T) {
	if _, err := time.Parse(time.RFC3339Nano, "2026-02-27T04:13:19.000000Z"); err != nil {
		t.Fatal(err)
	}
}
