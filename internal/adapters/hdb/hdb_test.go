package hdb

import (
	"bytes"
	"context"
	"crypto/aes"
	"encoding/base64"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
)

type testFetcher struct{ body []byte }

func (f testFetcher) Get(context.Context, string) (fetch.Response, error) {
	return fetch.Response{StatusCode: 200, Body: ioNopCloser{Reader: bytes.NewReader(f.body)}}, nil
}

type ioNopCloser struct{ *bytes.Reader }

func (ioNopCloser) Close() error { return nil }

func TestDiscoverDecryptsAndPairsReportsWithDates(t *testing.T) {
	plain := []byte(`{"menuList":[{"id":104000,"name":"2026","content":"<p><a href=\"https://cdn.hdbank.com.vn/report.pdf\">Báo cáo tài chính hợp nhất Quý 2</a></p><p>Ngày 30/07/2026 vào lúc 17:00:00</p><p><a href=\"https://cdn.hdbank.com.vn/explanation.pdf\">Giải trình</a></p><p>Ngày 30/07/2026</p>"}]}`)
	adapter := NewAdapter(testFetcher{body: encryptForTest(t, plain)}, nil)
	items, err := adapter.Discover(context.Background(), domain.Source{ID: "ir-hdb", SeedURL: "https://hdbank.com.vn/ir", AllowedArtifactHosts: []string{"hdbank.com.vn", "cdn.hdbank.com.vn"}}, domain.Issuer{ID: "issuer-hdb", Ticker: "HDB"}, adapters.DateWindow{From: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ArtifactURL != "https://cdn.hdbank.com.vn/report.pdf" || !items[0].PublishedAt.Equal(time.Date(2026, 7, 30, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("items = %+v", items)
	}
}

func encryptForTest(t *testing.T, plain []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	padding := block.BlockSize() - len(plain)%block.BlockSize()
	plain = append(append([]byte(nil), plain...), bytes.Repeat([]byte{byte(padding)}, padding)...)
	ciphertext := make([]byte, len(plain))
	for offset := 0; offset < len(plain); offset += block.BlockSize() {
		block.Encrypt(ciphertext[offset:], plain[offset:])
	}
	return []byte(base64.StdEncoding.EncodeToString(ciphertext))
}
