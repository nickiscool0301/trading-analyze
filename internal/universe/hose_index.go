package universe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"

	"trading-analyze/internal/fetch"
)

const (
	hoseVN30IndexURL  = "https://api.hsx.vn/l/api/v1/1/indicies/5/securities"
	hoseVN30PageSize  = 10
	maxHOSEIndexPages = 10
)

// IndexSnapshot is a dated membership response from the HOSE index API.
// Evidence contains the raw paginated responses in a replayable envelope.
type IndexSnapshot struct {
	Members     []MemberInput
	EvidenceURL string
	Evidence    []byte
}

type indexFetcher interface {
	Get(context.Context, string) (fetch.Response, error)
}

type hoseIndexPage struct {
	Success bool `json:"success"`
	Data    struct {
		List []struct {
			Code string `json:"code"`
			Name string `json:"name"`
		} `json:"list"`
		Paging struct {
			PageIndex  int `json:"pageIndex"`
			TotalPages int `json:"totalPages"`
			TotalCount int `json:"totalCount"`
		} `json:"paging"`
	} `json:"data"`
}

type hoseIndexEvidence struct {
	Index      string            `json:"index"`
	SourceURL  string            `json:"source_url"`
	PageSize   int               `json:"page_size"`
	TotalPages int               `json:"total_pages"`
	Pages      []json.RawMessage `json:"pages"`
}

// FetchHOSEVN30 obtains the current VN30 membership from HOSE's public index
// endpoint. It intentionally uses the endpoint's supported page size.
func FetchHOSEVN30(ctx context.Context, client indexFetcher) (IndexSnapshot, error) {
	if client == nil {
		return IndexSnapshot{}, errors.New("nil HOSE index client")
	}
	var members []MemberInput
	var pages []json.RawMessage
	totalPages := 0
	for pageIndex := 1; pageIndex <= maxHOSEIndexPages; pageIndex++ {
		url := fmt.Sprintf("%s?pageIndex=%d&pageSize=%d", hoseVN30IndexURL, pageIndex, hoseVN30PageSize)
		response, err := client.Get(fetch.WithAllowedHosts(ctx, []string{"api.hsx.vn"}), url)
		if err != nil {
			return IndexSnapshot{}, fmt.Errorf("fetch HOSE VN30 page %d: %w", pageIndex, err)
		}
		if response.Body == nil {
			return IndexSnapshot{}, fmt.Errorf("fetch HOSE VN30 page %d: nil response body", pageIndex)
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 2<<20))
		closeErr := response.Body.Close()
		if readErr != nil || closeErr != nil {
			return IndexSnapshot{}, fmt.Errorf("read HOSE VN30 page %d: %w", pageIndex, errors.Join(readErr, closeErr))
		}
		var page hoseIndexPage
		if err := json.Unmarshal(body, &page); err != nil {
			return IndexSnapshot{}, fmt.Errorf("decode HOSE VN30 page %d: %w", pageIndex, err)
		}
		if !page.Success {
			return IndexSnapshot{}, fmt.Errorf("decode HOSE VN30 page %d: unsuccessful response", pageIndex)
		}
		pages = append(pages, json.RawMessage(body))
		for _, item := range page.Data.List {
			if item.Code == "" || item.Name == "" {
				return IndexSnapshot{}, fmt.Errorf("decode HOSE VN30 page %d: incomplete security record", pageIndex)
			}
			members = append(members, MemberInput{Ticker: item.Code, LegalName: item.Name, Venue: "HOSE"})
		}
		if page.Data.Paging.TotalPages > totalPages {
			totalPages = page.Data.Paging.TotalPages
		}
		if totalPages == 0 || pageIndex >= totalPages {
			break
		}
	}
	if len(members) != 30 {
		return IndexSnapshot{}, fmt.Errorf("HOSE VN30 returned %d members, want 30", len(members))
	}
	sort.Slice(members, func(i, j int) bool { return members[i].Ticker < members[j].Ticker })
	seen := make(map[string]struct{}, len(members))
	for _, member := range members {
		if _, exists := seen[member.Ticker]; exists {
			return IndexSnapshot{}, fmt.Errorf("HOSE VN30 returned duplicate ticker %s", member.Ticker)
		}
		seen[member.Ticker] = struct{}{}
	}
	evidence, err := json.Marshal(hoseIndexEvidence{Index: "VN30", SourceURL: hoseVN30IndexURL, PageSize: hoseVN30PageSize, TotalPages: totalPages, Pages: pages})
	if err != nil {
		return IndexSnapshot{}, fmt.Errorf("encode HOSE VN30 evidence: %w", err)
	}
	return IndexSnapshot{Members: members, EvidenceURL: hoseVN30IndexURL, Evidence: evidence}, nil
}
