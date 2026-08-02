package config

import (
	"errors"
	"os"
	"reflect"
	"sort"
	"testing"

	"gopkg.in/yaml.v3"
	"trading-analyze/internal/domain"
)

func TestLoadVN30SourceMatrixExactlyMatchesBrief(t *testing.T) {
	sources, err := LoadSources("../../configs/sources.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 32 {
		t.Fatalf("got %d sources, want 31 IR plus 1 HOSE", len(sources))
	}
	wantTickers := []string{"ACB", "BID", "BSR", "CTG", "FPT", "GAS", "GVR", "HDB", "HPG", "LPB", "MBB", "MSN", "MWG", "PLX", "SAB", "SHB", "SSB", "SSI", "STB", "TCB", "TPB", "VCB", "VHM", "VIB", "VIC", "VJC", "VNM", "VPB", "VPL", "VRE"}
	wantURLs := map[string]string{
		"ACB": "https://acb.com.vn/nha-dau-tu", "BID": "https://bidv.com.vn/bidv/quan-he-nha-dau-tu/bao-cao-va-tai-lieu/baocaotaichinh/khac/name24", "BSR": "https://bsr.com.vn/bao-cao-tai-chinh", "CTG": "https://investor.vietinbank.vn/vi/periodicreports.aspx", "FPT": "https://fpt.com/en/ir/report?tab=3", "GAS": "https://www.pvgas.com.vn/quan-he-co-%C4%91ong", "GVR": "https://vrg.vn/en/investor-relations/financial-statements/", "HDB": "https://hdbank.com.vn/vi/investor/thong-tin-nhadau-tu/bao-cao-tai-chinh", "HPG": "https://www.hoaphat.com.vn/quan-he-co-dong/bao-cao-tai-chinh", "LPB": "https://lpbank.com.vn/nha-dau-tu/bao-cao", "MBB": "https://www.mbbank.com.vn/Investor/nha-", "MSN": "https://www.masangroup.com/vi/investor-relations/", "MWG": "https://mwg.vn/bao-cao", "PLX": "https://petrolimex.com.vn/bao-cao-nha-dau-tu.html", "SAB": "https://www.sabeco.com.vn/co-dong/bao-cao-tai-chinh/luu-tru", "SHB": "https://www.shb.com.vn/category/nha-dau-tu/bao-cao-tai-chinh/", "SSB": "https://www.seabank.com.vn/nha-dau-tu/bao-cao-tai-chinh", "SSI": "https://www.ssi.com.vn/en/investor-relation/financial-report", "STB": "https://www.sacombank.com.vn/trang-chu/nha-dau-tu/bao-cao.html", "TCB": "https://techcombank.com/en/investors/financial-information/financial-statements-vas", "TPB": "https://tpb.vn/nha-dau-tu/bao-cao-tai-chinh", "VCB": "https://vietcombank.com.vn/vi-VN/Nha-dau-tu", "VHM": "https://vinhomes.vn/en/bao-cao-tai-chinh", "VIB": "https://www.vib.com.vn/vn/nha-dau-tu/cong-bo-thong-tin", "VIC": "https://vingroup.net/en/investor-relations/financial-statement", "VNM": "https://www.vinamilk.com.vn/en/investor/reports/financial/", "VPB": "https://www.vpbank.com.vn/en/quan-he-nha-", "VPL": "https://vinpearl.com/en/bao-cao-tai-chinh", "VRE": "https://ir.vincom.com.vn/en/financial-statements-presentations/",
	}
	wantVJCURLs := map[string]string{
		"ir-vjc-audited":   "https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-kiem-toan",
		"ir-vjc-quarterly": "https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-quy",
	}
	counts := map[string]int{}
	for _, source := range sources {
		if source.OwnerKind == domain.SourceIssuerIR {
			counts[source.Ticker]++
			if source.Ticker != "VJC" && source.SeedURL != wantURLs[source.Ticker] {
				t.Errorf("%s seed = %q, want %q", source.Ticker, source.SeedURL, wantURLs[source.Ticker])
			}
			if want, ok := wantVJCURLs[source.ID]; ok && source.SeedURL != want {
				t.Errorf("%s seed = %q, want %q", source.ID, source.SeedURL, want)
			}
		}
	}
	if got := sortedKeys(counts); !equalStrings(got, wantTickers) {
		t.Fatalf("issuer tickers = %v, want %v", got, wantTickers)
	}
	if counts["VJC"] != 2 {
		t.Fatalf("VJC source count = %d, want 2", counts["VJC"])
	}
	for ticker, count := range counts {
		if ticker != "VJC" && count != 1 {
			t.Errorf("%s source count = %d, want 1", ticker, count)
		}
	}
	if sources[0].OwnerKind != domain.SourceExchange || sources[0].ID != "hose-disclosures" {
		t.Fatalf("missing HOSE source: %#v", sources[0])
	}
	if len(wantURLs) != 29 {
		t.Fatalf("test matrix accidentally has %d non-VJC URLs", len(wantURLs))
	}
}

func sortedKeys(values map[string]int) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func TestVN30RegistryEnabledIRTickersExactlyMatchDevelopmentSnapshot(t *testing.T) {
	sources, err := LoadSources("../../configs/sources.yaml")
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile("../../configs/universe/vn30-development.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot struct {
		Members []struct {
			Ticker string `yaml:"ticker"`
		} `yaml:"members"`
	}
	if err := yaml.Unmarshal(body, &snapshot); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, member := range snapshot.Members {
		want[member.Ticker] = true
	}
	got := map[string]bool{}
	for _, source := range sources {
		if source.OwnerKind == domain.SourceIssuerIR && source.Enabled {
			got[source.Ticker] = true
		}
	}
	if len(got) == 0 {
		t.Fatal("no enabled issuer IR sources")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("enabled IR tickers = %v, snapshot = %v", sortedBoolKeys(got), sortedBoolKeys(want))
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sortedBoolKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func TestLoadSourcesRejectsNonFirstPartyHost(t *testing.T) {
	_, err := decodeSources([]byte("sources:\n- id: bad\n  ticker: HPG\n  owner_kind: issuer_ir\n  name: bad\n  seed_url: https://cafef.vn/hpg\n  adapter_kind: html\n  cadence: weekly\n  allowed_artifact_hosts: [cafef.vn]\n"))
	if !errors.Is(err, ErrDisallowedSource) {
		t.Fatalf("got %v", err)
	}
}

func TestLoadSourcesRejectsStrictPolicyViolations(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want error
	}{
		{"duplicate id", "sources:\n- id: x\n  owner_kind: exchange\n  name: X\n  seed_url: https://hose.vn\n  adapter_kind: hose_disclosures\n  cadence: daily\n  allowed_artifact_hosts: [hose.vn]\n- id: x\n  owner_kind: exchange\n  name: Y\n  seed_url: https://hose.vn\n  adapter_kind: hose_disclosures\n  cadence: daily\n  allowed_artifact_hosts: [hose.vn]\n", ErrDuplicateSourceID},
		{"unknown adapter", "sources:\n- id: x\n  owner_kind: exchange\n  name: X\n  seed_url: https://hose.vn\n  adapter_kind: mystery\n  cadence: daily\n  allowed_artifact_hosts: [hose.vn]\n", ErrUnknownAdapter},
		{"unknown cadence", "sources:\n- id: x\n  owner_kind: exchange\n  name: X\n  seed_url: https://hose.vn\n  adapter_kind: hose_disclosures\n  cadence: hourly\n  allowed_artifact_hosts: [hose.vn]\n", ErrUnknownCadence},
		{"userinfo", "sources:\n- id: x\n  owner_kind: exchange\n  name: X\n  seed_url: https://user:pass@hose.vn\n  adapter_kind: hose_disclosures\n  cadence: daily\n  allowed_artifact_hosts: [hose.vn]\n", ErrInvalidSourceURL},
		{"issuer missing ticker", "sources:\n- id: x\n  owner_kind: issuer_ir\n  name: X\n  seed_url: https://x.vn/ir\n  adapter_kind: html\n  cadence: weekly\n  allowed_artifact_hosts: [x.vn]\n", ErrInvalidSource},
		{"exchange ticker", "sources:\n- id: x\n  ticker: X\n  owner_kind: exchange\n  name: X\n  seed_url: https://hose.vn\n  adapter_kind: hose_disclosures\n  cadence: daily\n  allowed_artifact_hosts: [hose.vn]\n", ErrInvalidSource},
		{"seed absent", "sources:\n- id: x\n  ticker: X\n  owner_kind: issuer_ir\n  name: X\n  seed_url: https://x.vn/ir\n  adapter_kind: html\n  cadence: weekly\n  allowed_artifact_hosts: [files.x.vn]\n", ErrInvalidSource},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := decodeSources([]byte(tt.yaml))
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestLoadSourcesAllowsDistinctIssuerSourcesButRejectsEquivalentRecords(t *testing.T) {
	duplicate := []byte("sources:\n- id: a\n  ticker: HPG\n  owner_kind: issuer_ir\n  name: A\n  seed_url: https://hpg.vn/ir\n  adapter_kind: html\n  cadence: weekly\n  allowed_artifact_hosts: [hpg.vn]\n- id: b\n  ticker: hpg\n  owner_kind: issuer_ir\n  name: B\n  seed_url: https://other.vn/ir\n  adapter_kind: html\n  cadence: weekly\n  allowed_artifact_hosts: [other.vn]\n")
	if _, err := decodeSources(duplicate); err != nil {
		t.Fatalf("distinct ticker sources rejected: %v", err)
	}
	equivalent := []byte("sources:\n- id: a\n  ticker: HPG\n  owner_kind: issuer_ir\n  name: A\n  seed_url: https://hpg.vn/ir\n  adapter_kind: html\n  cadence: weekly\n  allowed_artifact_hosts: [hpg.vn]\n- id: b\n  ticker: hpg\n  owner_kind: issuer_ir\n  name: A\n  seed_url: https://hpg.vn/ir\n  adapter_kind: html\n  cadence: weekly\n  allowed_artifact_hosts: [hpg.vn]\n")
	if _, err := decodeSources(equivalent); !errors.Is(err, ErrDuplicateSourceRecord) {
		t.Fatalf("equivalent source error = %v", err)
	}
	trailing := append(duplicate[:0:0], []byte("sources: []\n---\nsources: []\n")...)
	if _, err := decodeSources(trailing); !errors.Is(err, ErrMultipleDocuments) {
		t.Fatalf("trailing document error = %v", err)
	}
}

func TestLoadSourcesEnforcesRegistrableDomainBoundary(t *testing.T) {
	_, err := decodeSources([]byte("sources:\n- id: x\n  ticker: HPG\n  owner_kind: issuer_ir\n  name: X\n  seed_url: https://hpg.com.vn/ir\n  adapter_kind: html\n  cadence: weekly\n  allowed_artifact_hosts: [hpg.com.vn, evil.com.vn]\n"))
	if !errors.Is(err, ErrDisallowedSource) {
		t.Fatalf("got %v", err)
	}
}

func TestNormalizeHostCanonicalizesAndRejectsInvalidHostForms(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
		err  bool
	}{
		{name: "ipv4", in: "192.0.2.1.", want: "192.0.2.1"},
		{name: "ipv6", in: "2001:db8::1", want: "2001:db8::1"},
		{name: "unicode", in: "bücher.example.", want: "xn--bcher-kva.example"},
		{name: "multiple trailing dots", in: "bücher.example..", err: true},
		{name: "public suffix", in: "com.vn", err: true},
		{name: "invalid", in: "bad host", err: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeHost(tt.in)
			if (err != nil) != tt.err || got != tt.want {
				t.Fatalf("normalizeHost(%q) = %q, %v; want %q, err=%v", tt.in, got, err, tt.want, tt.err)
			}
		})
	}
}

func TestFirstPartyHostUsesUnicodePunycodeAndSuffixBoundaries(t *testing.T) {
	valid := []string{"xn--bcher-kva.example", "bücher.example"}
	for _, host := range valid {
		if !sameFirstPartyHost("bücher.example", host) {
			t.Fatalf("host %q was not treated as first-party equivalent", host)
		}
	}
	for _, host := range []string{"evil.com.vn", "example.com.vn.evil", "cafef.vn.example"} {
		if sameFirstPartyHost("issuer.com.vn", host) {
			t.Fatalf("host %q crossed first-party boundary", host)
		}
	}
	for _, tt := range []struct {
		seed, artifact string
		want           bool
	}{
		{"192.0.2.1.", "192.0.2.1", true},
		{"192.0.2.1", "192.0.2.2", false},
		{"[2001:db8::1]", "2001:db8::1", true},
		{"2001:db8::1", "2001:db8::2", false},
	} {
		if got := sameFirstPartyHost(tt.seed, tt.artifact); got != tt.want {
			t.Errorf("sameFirstPartyHost(%q, %q) = %v, want %v", tt.seed, tt.artifact, got, tt.want)
		}
	}
}
