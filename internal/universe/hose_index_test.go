package universe

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"

	"trading-analyze/internal/fetch"
)

func TestFetchHOSEVN30PaginatesAndArchivesRawEvidence(t *testing.T) {
	client := &hoseIndexFixture{pages: map[int]string{
		1: indexPage(1, 3, 30, []string{"VIC", "ACB"}),
		2: indexPage(2, 3, 30, []string{"FPT", "HPG"}),
		3: indexPage(3, 3, 30, fixtureTickers(26)),
	}}
	snapshot, err := FetchHOSEVN30(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Members) != 30 || snapshot.Members[0].Ticker != "ACB" || snapshot.Members[len(snapshot.Members)-1].Ticker != "VRE" {
		t.Fatalf("members = %#v", snapshot.Members)
	}
	if !strings.Contains(string(snapshot.Evidence), `"page_size":10`) || len(client.urls) != 3 {
		t.Fatalf("evidence/pages = %s / %v", snapshot.Evidence, client.urls)
	}
}

func TestFetchHOSEVN30RejectsDuplicateMembers(t *testing.T) {
	client := &hoseIndexFixture{pages: map[int]string{
		1: indexPage(1, 1, 30, append([]string{"ACB"}, fixtureTickers(29)...)),
	}}
	if _, err := FetchHOSEVN30(context.Background(), client); err == nil || !strings.Contains(err.Error(), "duplicate ticker") {
		t.Fatalf("err = %v", err)
	}
}

type hoseIndexFixture struct {
	pages map[int]string
	urls  []string
}

func (f *hoseIndexFixture) Get(_ context.Context, url string) (fetch.Response, error) {
	f.urls = append(f.urls, url)
	var page int
	if _, err := fmt.Sscanf(url, "https://api.hsx.vn/l/api/v1/1/indicies/5/securities?pageIndex=%d", &page); err != nil {
		return fetch.Response{}, err
	}
	return fetch.Response{Body: io.NopCloser(strings.NewReader(f.pages[page]))}, nil
}

func indexPage(index, totalPages, totalCount int, tickers []string) string {
	var records []string
	for _, ticker := range tickers {
		records = append(records, `{"code":"`+ticker+`","name":"`+ticker+` Corporation"}`)
	}
	return `{"success":true,"data":{"list":[` + strings.Join(records, ",") + `],"paging":{"pageIndex":` + strconv.Itoa(index) + `,"totalPages":` + strconv.Itoa(totalPages) + `,"totalCount":` + strconv.Itoa(totalCount) + `}}}`
}

func fixtureTickers(n int) []string {
	tickers := []string{"BID", "CTG", "DGC", "GAS", "GVR", "HDB", "LPB", "MBB", "MSN", "MWG", "PLX", "SAB", "SHB", "SSB", "SSI", "STB", "TCB", "TPB", "VCB", "VHM", "VIB", "VJC", "VNM", "VPB", "VPL", "VRE", "BSR", "VRE", "FPT"}
	return tickers[:n]
}
