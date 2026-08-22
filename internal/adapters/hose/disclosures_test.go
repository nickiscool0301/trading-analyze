package hose

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
)

func TestDisclosureAdapterFindsTickerReportsInWindow(t *testing.T) {
	payload := readFixture(t, "testdata/hose/disclosures.json")
	browser := &browserStub{jsonBodies: [][]byte{payload}}
	adapter := NewDisclosureAdapter(browser, fetcherStub{})
	items, err := adapter.Discover(context.Background(),
		domain.Source{ID: "hose-disclosures", SeedURL: "https://hose.example/vi/thong-tin-cong-bo", AllowedArtifactHosts: []string{"staticfile.hsx.vn"}},
		domain.Issuer{ID: "issuer-hpg", Ticker: "HPG"},
		adapters.DateWindow{From: date(2025, 1, 1), To: date(2025, 12, 31, 23, 59, 59)},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %+v", items)
	}
	if got := []string{items[0].ArtifactURL, items[1].ArtifactURL}; !slices.Equal(got, []string{
		"https://staticfile.hsx.vn/reports/hpg-q1-2025.pdf",
		"https://staticfile.hsx.vn/reports/hpg-q2-2025.pdf",
	}) {
		t.Fatalf("artifact order = %v", got)
	}
	for _, item := range items {
		if item.SourceID != "hose-disclosures" || item.IssuerID != "issuer-hpg" || item.LandingURL != "https://hose.example/vi/thong-tin-cong-bo" || item.ArtifactURL == "" {
			t.Fatalf("incomplete candidate: %+v", item)
		}
		if strings.Contains(item.LandingURL, "api") {
			t.Fatalf("private endpoint leaked into provenance: %+v", item)
		}
		if _, leaked := item.Metadata["artifact_response_url"]; leaked {
			t.Fatalf("private endpoint metadata leaked into candidate: %+v", item)
		}
		if item.PublishedAt == nil || item.PublishedAt.Location() != time.UTC {
			t.Fatalf("published timestamp = %v", item.PublishedAt)
		}
	}
	if !items[0].PublishedAt.Equal(time.Date(2025, 3, 31, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("published timestamp = %v", items[0].PublishedAt)
	}
}

func TestDisclosureAdapterUsesCurrentOfficialHOSEAPIs(t *testing.T) {
	fetcher := &apiFetcherStub{responses: map[string]string{
		"/l/api/v1/1/securities/stock?":       `{"success":true,"data":{"list":[{"id":2458,"code":"HPG"}]}}`,
		"/n/api/v1/1/news/securities/2458/1?": `{"success":true,"data":{"list":[{"id":101,"title":"HPG: BCTC Q2 2025","postedDate":1751328000},{"id":102,"title":"HPG: Nghị quyết HĐQT","postedDate":1751328000}],"paging":{"totalPages":1}}}`,
		"/m/api/v1/1/mediafiles/1/101?":       `{"success":true,"data":{"list":[{"fileName":"HPG BCTC Q2.pdf","fileType":".pdf","filePath":"~/Uploads/HPG BCTC Q2.pdf"},{"fileName":"readme.txt","fileType":".txt","filePath":"~/Uploads/readme.txt"}]}}`,
	}}
	items, err := NewDisclosureAdapter(nil, fetcher).Discover(context.Background(),
		domain.Source{ID: "hose-disclosures", SeedURL: "https://www.hsx.vn/vi/thong-tin-cong-bo", AllowedArtifactHosts: []string{"staticfile.hsx.vn"}},
		domain.Issuer{ID: "issuer-hpg", Ticker: "HPG"},
		adapters.DateWindow{From: date(2025, 1, 1), To: date(2025, 12, 31)},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("candidates = %+v", items)
	}
	item := items[0]
	if item.ArtifactURL != "https://staticfile.hsx.vn/Uploads/HPG%20BCTC%20Q2.pdf" || item.LandingURL != "https://www.hsx.vn/vi/thong-tin-cong-bo" {
		t.Fatalf("candidate = %+v", item)
	}
	if item.PublishedAt == nil || !item.PublishedAt.Equal(time.Unix(1751328000, 0).UTC()) || item.Metadata["news_id"] != int64(101) {
		t.Fatalf("candidate metadata = %+v", item)
	}
	if len(fetcher.requests) != 3 || strings.Contains(strings.Join(fetcher.requests, "\n"), "/mediafiles/1/102") {
		t.Fatalf("API requests = %v", fetcher.requests)
	}
}

func TestExtractRecordsWalksMixedValuesAndDeduplicatesDeterministically(t *testing.T) {
	body := []byte(`{"z":null,"n":3,"rows":[{"SYMBOL":"hpg","TITLE":"BCTC Q1 2025","DATE":"31/03/2025","URL":"/a.pdf"},null,[{"code":"HPG","subject":"BCTC Q1 2025","publishDate":"2025-03-31T00:00:00+07:00","downloadUrl":"/a.pdf"}],{"ticker":"HPG","headline":"BCTC Q2 2025","createdAt":"2025-06-30T17:00:00Z","fileUrl":"https://staticfile.hsx.vn/b.pdf"}]}`)
	records, err := ExtractRecords(body, defaultAliases)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 || records[0].Ticker != "HPG" || records[1].Ticker != "HPG" {
		t.Fatalf("records = %+v", records)
	}
}

func TestDisclosureAdapterRejectsFalsePositiveTitlesAndUnsafeArtifacts(t *testing.T) {
	payload := []byte(`[{"symbol":"HPG","title":"Annual report 2025","date":"2025-03-31","url":"/annual.pdf"},{"symbol":"HPG","title":"BCTC Q1 2025","date":"2025-03-31","url":"https://user:pass@staticfile.hsx.vn/q1.pdf"},{"symbol":"HPG","title":"BCTC Q2 2025","date":"2025-06-30","url":"https://evil.example/q2.pdf"}]`)
	items, err := NewDisclosureAdapter(&browserStub{jsonBodies: [][]byte{payload}}, fetcherStub{}).Discover(context.Background(), disclosureSource(), domain.Issuer{ID: "issuer-hpg", Ticker: "HPG"}, fullWindow())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("unsafe or false-positive candidates = %+v", items)
	}
}

func TestDisclosureAdapterRejectsHOSEFinancialReportNotices(t *testing.T) {
	payload := []byte(`[{
		"symbol":"HPG","title":"Giải trình BCTC Q1 2025","date":"2025-03-31","url":"/explanation.pdf"
	}, {
		"symbol":"HPG","title":"BCTC HN Q1 2025","date":"2025-03-31","url":"/consolidated.pdf"
	}]`)
	items, err := NewDisclosureAdapter(&browserStub{jsonBodies: [][]byte{payload}}, fetcherStub{}).Discover(context.Background(), disclosureSource(), domain.Issuer{ID: "issuer-hpg", Ticker: "HPG"}, fullWindow())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].OriginalTitle != "BCTC HN Q1 2025" {
		t.Fatalf("items = %+v", items)
	}
}

func TestDisclosureAdapterReturnsSourceDriftForValidPayloadWithoutRecognizableRecords(t *testing.T) {
	browser := &browserStub{html: string(readFixture(t, "testdata/hose/disclosure-page.html")), jsonBodies: [][]byte{[]byte(`{"items":[]}`)}}
	_, err := NewDisclosureAdapter(browser, fetcherStub{}).Discover(context.Background(), disclosureSource(), domain.Issuer{Ticker: "HPG"}, fullWindow())
	var drift *ErrSourceDrift
	if !errors.As(err, &drift) || drift.Fingerprint == "" || drift.HTMLBytes == 0 {
		t.Fatalf("err=%v", err)
	}
}

func TestExtractRecordsReportsMalformedPayloadSeparatelyFromDrift(t *testing.T) {
	_, err := ExtractRecords([]byte(`{"items":`), defaultAliases)
	var drift *ErrSourceDrift
	if err == nil || errors.As(err, &drift) {
		t.Fatalf("malformed payload error = %v", err)
	}
}

func TestParseHOSEDatesUsesExplicitFormatsAndTimezone(t *testing.T) {
	cases := map[string]time.Time{
		"31/03/2025":                time.Date(2025, 3, 31, 0, 0, 0, 0, time.UTC),
		"2025-06-30":                time.Date(2025, 6, 30, 0, 0, 0, 0, time.UTC),
		"2025-09-30T23:00:00-07:00": time.Date(2025, 10, 1, 6, 0, 0, 0, time.UTC),
	}
	for raw, want := range cases {
		got, err := parseHOSEDate(raw)
		if err != nil || !got.Equal(want) {
			t.Errorf("parseHOSEDate(%q) = %v, %v; want %v", raw, got, err, want)
		}
	}
}

func TestSearchInputHelpersNormalizeVietnameseControls(t *testing.T) {
	if !hasNormalizedLabel("Mã chứng khoán", "ma chung khoan") || !hasNormalizedLabel("Từ ngày", "tu ngay") || !hasNormalizedLabel("Xem kết quả", "xem ket qua") {
		t.Fatal("control normalization did not fold case or accents")
	}
	if !sameExactValue("HPG", "hpg") || sameExactValue("HPG", "HP G") {
		t.Fatal("ticker comparison is not exact")
	}
}

func TestHOSEWindowUsesInclusiveUTCCalendarDates(t *testing.T) {
	value := time.Date(2025, 12, 31, 23, 30, 0, 0, time.FixedZone("ICT", 7*60*60))
	window := adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)}
	if !withinWindow(value, window) {
		t.Fatalf("Dec 31 record excluded from inclusive window: %v", value)
	}
}

func TestSearchControlScriptSetsAllFormControlTypesAndNearbyText(t *testing.T) {
	script := searchControlScript()
	for _, fragment := range []string{"HTMLInputElement", "HTMLTextAreaElement", "HTMLSelectElement", "closest", "previousElementSibling", "nextElementSibling", "input", "change"} {
		if !strings.Contains(script, fragment) {
			t.Fatalf("control script missing %q", fragment)
		}
	}
	if strings.Contains(script, "parentElement.innerText") {
		t.Fatal("control script uses whole parent text")
	}
}

func TestControlMatcherUsesNearestLabelsAndRejectsAmbiguousTies(t *testing.T) {
	controls := []controlCandidate{
		{ID: "ticker", AssociatedLabel: "Mã chứng khoán", LocalText: "Mã chứng khoán"},
		{ID: "from", AssociatedLabel: "Từ ngày", LocalText: "Từ ngày"},
		{ID: "to", AssociatedLabel: "Đến ngày", LocalText: "Đến ngày"},
	}
	for wanted, expected := range map[string]string{"ma chung khoan": "ticker", "tu ngay": "from", "den ngay": "to"} {
		got, err := chooseControl(controls, wanted)
		if err != nil || got.ID != expected {
			t.Fatalf("chooseControl(%q) = %+v, %v", wanted, got, err)
		}
	}
	_, err := chooseControl([]controlCandidate{{ID: "a", AssociatedLabel: "Từ ngày"}, {ID: "b", AssociatedLabel: "Từ ngày"}}, "tu ngay")
	if !errors.Is(err, ErrAmbiguousControl) {
		t.Fatalf("ambiguous control error = %v", err)
	}
}

func TestPaginationReadinessUsesResponseCompletionOrPageChange(t *testing.T) {
	if paginationReady("same", "same", true) || !paginationReady("before", "after", true) || paginationReady("before", "after", false) {
		t.Fatal("pagination readiness is not lifecycle-based")
	}
}

func TestDateWindowValidationUsesSameUTCCalendarDates(t *testing.T) {
	from := time.Date(2025, 12, 31, 23, 30, 0, 0, time.FixedZone("west", -7*60*60))
	to := time.Date(2026, 1, 1, 8, 15, 0, 0, time.FixedZone("east", 7*60*60))
	if !validDateWindow(adapters.DateWindow{From: from, To: to}) {
		t.Fatalf("same normalized calendar date rejected: %v -> %v", from, to)
	}
}

func TestSearchDateValuesUseNormalizedUTCCalendarDates(t *testing.T) {
	from := time.Date(2025, 12, 31, 23, 30, 0, 0, time.FixedZone("west", -7*60*60))
	to := time.Date(2026, 1, 1, 8, 15, 0, 0, time.FixedZone("east", 7*60*60))
	gotFrom, gotTo := searchDateValues(adapters.DateWindow{From: from, To: to})
	if gotFrom != "01/01/2026" || gotTo != "01/01/2026" {
		t.Fatalf("submitted dates = %q, %q", gotFrom, gotTo)
	}
}

func TestSourceDriftPreservesHTMLFingerprintError(t *testing.T) {
	browser := &browserStub{jsonBodies: [][]byte{[]byte(`{"items":[]}`)}, htmlErr: errors.New("renderer closed")}
	_, err := NewDisclosureAdapter(browser, fetcherStub{}).Discover(context.Background(), disclosureSource(), domain.Issuer{Ticker: "HPG"}, fullWindow())
	var drift *ErrSourceDrift
	if !errors.As(err, &drift) || drift.FingerprintError != "renderer closed" {
		t.Fatalf("err=%v", err)
	}
}

func disclosureSource() domain.Source {
	return domain.Source{ID: "hose-disclosures", SeedURL: "https://hose.example/vi/thong-tin-cong-bo", AllowedArtifactHosts: []string{"staticfile.hsx.vn"}}
}

func fullWindow() adapters.DateWindow {
	return adapters.DateWindow{From: date(2025, 1, 1), To: date(2025, 12, 31, 23, 59, 59)}
}

func date(year int, month time.Month, day int, clock ...int) time.Time {
	hour, minute, second := 0, 0, 0
	if len(clock) > 0 {
		hour = clock[0]
	}
	if len(clock) > 1 {
		minute = clock[1]
	}
	if len(clock) > 2 {
		second = clock[2]
	}
	return time.Date(year, month, day, hour, minute, second, 0, time.UTC)
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

type browserStub struct {
	jsonBodies [][]byte
	html       string
	gotTicker  string
	gotFrom    string
	gotTo      string
	htmlErr    error
}

func (b *browserStub) Search(_ context.Context, _, ticker string, _ adapters.DateWindow, _ *regexp.Regexp) ([][]byte, error) {
	b.gotTicker = ticker
	return b.jsonBodies, nil
}
func (b *browserStub) HTML(_ context.Context, _ string) (string, error) { return b.html, b.htmlErr }

type fetcherStub struct{}

func (fetcherStub) Get(context.Context, string) (fetch.Response, error) {
	return fetch.Response{Body: io.NopCloser(strings.NewReader("pdf")), StatusCode: http.StatusOK}, nil
}

type apiFetcherStub struct {
	responses map[string]string
	requests  []string
}

func (f *apiFetcherStub) Get(_ context.Context, rawURL string) (fetch.Response, error) {
	f.requests = append(f.requests, rawURL)
	for prefix, body := range f.responses {
		if strings.Contains(rawURL, prefix) {
			return fetch.Response{Body: io.NopCloser(strings.NewReader(body)), StatusCode: http.StatusOK}, nil
		}
	}
	return fetch.Response{}, errors.New("unexpected API URL: " + rawURL)
}

var _ json.Marshaler = (*json.RawMessage)(nil)
var _ adapters.SourceAdapter = (*DisclosureAdapter)(nil)
