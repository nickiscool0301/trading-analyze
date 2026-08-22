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
	if len(sources) != 33 {
		t.Fatalf("got %d sources, want 32 IR plus 1 HOSE", len(sources))
	}
	wantTickers := []string{"ACB", "BID", "BSR", "CTG", "DGC", "FPT", "GAS", "GVR", "HDB", "HPG", "LPB", "MBB", "MSN", "MWG", "PLX", "SAB", "SHB", "SSB", "SSI", "STB", "TCB", "TPB", "VCB", "VHM", "VIB", "VIC", "VJC", "VNM", "VPB", "VPL", "VRE"}
	wantURLs := map[string]string{
		"ACB": "https://acb.com.vn/nha-dau-tu", "BID": "https://bidv.com.vn/bidv/quan-he-nha-dau-tu/bao-cao-va-tai-lieu/baocaotaichinh/khac/name24", "BSR": "https://bsr.com.vn/bao-cao-tai-chinh", "CTG": "https://investor.vietinbank.vn/vi/periodicreports.aspx", "DGC": "https://ducgiangchem.vn/category/quan-he-co-dong/?page_number_0=1", "FPT": "https://fpt.com/en/ir/report?tab=3", "GAS": "https://www.pvgas.com.vn/quan-he-co-%C4%91ong", "GVR": "https://vrg.vn/en/investor-relations/financial-statements/", "HDB": "https://hdbank.com.vn/vi/investor/thong-tin-nhadau-tu/bao-cao-tai-chinh", "HPG": "https://www.hoaphat.com.vn/quan-he-co-dong/bao-cao-tai-chinh", "LPB": "https://lpbank.com.vn/nha-dau-tu/bao-cao", "MBB": "https://www.mbbank.com.vn/Investor/nha-", "MSN": "https://www.masangroup.com/vi/investor-relations/", "MWG": "https://mwg.vn/bao-cao", "PLX": "https://petrolimex.com.vn/bao-cao-nha-dau-tu.html", "SAB": "https://www.sabeco.com.vn/co-dong/bao-cao-tai-chinh/luu-tru", "SHB": "https://www.shb.com.vn/category/nha-dau-tu/bao-cao-tai-chinh/", "SSB": "https://www.seabank.com.vn/nha-dau-tu/bao-cao-tai-chinh", "SSI": "https://www.ssi.com.vn/en/investor-relation/financial-report", "STB": "https://www.sacombank.com.vn/trang-chu/nha-dau-tu/bao-cao.html", "TCB": "https://techcombank.com/en/investors/financial-information/financial-statements-vas", "TPB": "https://tpb.vn/nha-dau-tu/bao-cao-tai-chinh", "VCB": "https://vietcombank.com.vn/vi-VN/Nha-dau-tu", "VHM": "https://vinhomes.vn/en/bao-cao-tai-chinh", "VIB": "https://www.vib.com.vn/vn/nha-dau-tu/cong-bo-thong-tin", "VIC": "https://vingroup.net/en/investor-relations/financial-statement", "VNM": "https://www.vinamilk.com.vn/en/investor/reports/financial/", "VPB": "https://www.vpbank.com.vn/en/quan-he-nha-", "VPL": "https://vinpearl.com/en/bao-cao-tai-chinh", "VRE": "https://ir.vincom.com.vn/en/financial-statements-presentations/",
	}
	wantVJCURLs := map[string]string{
		"ir-vjc-audited":   "https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-kiem-toan",
		"ir-vjc-quarterly": "https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-quy",
	}
	wantURLs["ACB"] = "https://acb.com.vn/nha-dau-tu/bao-cao-tai-chinh"
	want := expectedVN30Sources()
	if len(want) != len(sources) {
		t.Fatalf("expected matrix has %d records, loaded %d", len(want), len(sources))
	}
	counts := map[string]int{}
	for _, source := range sources {
		expected, ok := want[source.ID]
		if !ok {
			t.Errorf("unexpected source ID %q", source.ID)
			continue
		}
		if !reflect.DeepEqual(source, expected) {
			t.Errorf("source %s = %#v, want %#v", source.ID, source, expected)
		}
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
	if len(wantURLs) != 30 {
		t.Fatalf("test matrix accidentally has %d non-VJC URLs", len(wantURLs))
	}
}

func expectedVN30Sources() map[string]domain.Source {
	const weekly = "weekly"
	return map[string]domain.Source{
		"hose-disclosures": {ID: "hose-disclosures", OwnerKind: domain.SourceExchange, Name: "HOSE issuer disclosures", SeedURL: "https://www.hsx.vn/vi/thong-tin-cong-bo", AdapterKind: domain.AdapterHOSEDisclosures, Cadence: "daily", AllowedArtifactHosts: []string{"staticfile.hsx.vn"}, Enabled: true},
		"ir-acb":           {ID: "ir-acb", Ticker: "ACB", OwnerKind: domain.SourceIssuerIR, Name: "ACB Investor Relations", SeedURL: "https://acb.com.vn/nha-dau-tu/bao-cao-tai-chinh", AdapterKind: domain.AdapterACBAPI, Cadence: weekly, AllowedArtifactHosts: []string{"acb.com.vn"}, Enabled: true},
		"ir-bid":           {ID: "ir-bid", Ticker: "BID", OwnerKind: domain.SourceIssuerIR, Name: "BIDV Financial Statements", SeedURL: "https://bidv.com.vn/bidv/quan-he-nha-dau-tu/bao-cao-va-tai-lieu/baocaotaichinh/khac/name24", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"bidv.com.vn"}, Enabled: true},
		"ir-bsr":           {ID: "ir-bsr", Ticker: "BSR", OwnerKind: domain.SourceIssuerIR, Name: "BSR Financial Statements", SeedURL: "https://bsr.com.vn/bao-cao-tai-chinh", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"bsr.com.vn"}, Enabled: true},
		"ir-ctg":           {ID: "ir-ctg", Ticker: "CTG", OwnerKind: domain.SourceIssuerIR, Name: "VietinBank Periodic Reports", SeedURL: "https://investor.vietinbank.vn/vi/periodicreports.aspx", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"investor.vietinbank.vn", "vietinbank.vn"}, Enabled: true},
		"ir-dgc":           {ID: "ir-dgc", Ticker: "DGC", OwnerKind: domain.SourceIssuerIR, Name: "Duc Giang Chemical Financial Statements", SeedURL: "https://ducgiangchem.vn/category/quan-he-co-dong/?page_number_0=1", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"ducgiangchem.vn"}, Enabled: true},
		"ir-fpt":           {ID: "ir-fpt", Ticker: "FPT", OwnerKind: domain.SourceIssuerIR, Name: "FPT Financial Reports", SeedURL: "https://fpt.com/en/ir/report?tab=3", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"fpt.com"}, Enabled: true},
		"ir-gas":           {ID: "ir-gas", Ticker: "GAS", OwnerKind: domain.SourceIssuerIR, Name: "PV GAS Shareholder Relations", SeedURL: "https://www.pvgas.com.vn/quan-he-co-%C4%91ong", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"pvgas.com.vn", "www.pvgas.com.vn"}, Enabled: true},
		"ir-gvr":           {ID: "ir-gvr", Ticker: "GVR", OwnerKind: domain.SourceIssuerIR, Name: "Vietnam Rubber Group Financial Statements", SeedURL: "https://vrg.vn/en/investor-relations/financial-statements/", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"vrg.vn"}, Enabled: true},
		"ir-hdb":           {ID: "ir-hdb", Ticker: "HDB", OwnerKind: domain.SourceIssuerIR, Name: "HDBank Financial Statements", SeedURL: "https://hdbank.com.vn/vi/investor/thong-tin-nhadau-tu/bao-cao-tai-chinh", AdapterKind: domain.AdapterHDBAPI, Cadence: weekly, AllowedArtifactHosts: []string{"cdn.hdbank.com.vn", "hdbank.com.vn"}, Enabled: true},
		"ir-hpg":           {ID: "ir-hpg", Ticker: "HPG", OwnerKind: domain.SourceIssuerIR, Name: "Hoa Phat Financial Statements", SeedURL: "https://www.hoaphat.com.vn/quan-he-co-dong/bao-cao-tai-chinh", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"file.hoaphat.com.vn", "hoaphat.com.vn", "www.hoaphat.com.vn"}, Enabled: true},
		"ir-lpb":           {ID: "ir-lpb", Ticker: "LPB", OwnerKind: domain.SourceIssuerIR, Name: "LPBank Reports", SeedURL: "https://lpbank.com.vn/nha-dau-tu/bao-cao", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"lpbank.com.vn"}, Enabled: true},
		"ir-mbb":           {ID: "ir-mbb", Ticker: "MBB", OwnerKind: domain.SourceIssuerIR, Name: "MBBank Investor Relations", SeedURL: "https://www.mbbank.com.vn/Investor/nha-", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"mbbank.com.vn", "www.mbbank.com.vn"}, Enabled: true},
		"ir-msn":           {ID: "ir-msn", Ticker: "MSN", OwnerKind: domain.SourceIssuerIR, Name: "Masan Investor Relations", SeedURL: "https://www.masangroup.com/vi/investor-relations/", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"masangroup.com", "www.masangroup.com"}, Enabled: true},
		"ir-mwg":           {ID: "ir-mwg", Ticker: "MWG", OwnerKind: domain.SourceIssuerIR, Name: "Mobile World Reports", SeedURL: "https://mwg.vn/bao-cao", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"mwg.vn", "www.mwg.vn"}, Enabled: true},
		"ir-plx":           {ID: "ir-plx", Ticker: "PLX", OwnerKind: domain.SourceIssuerIR, Name: "Petrolimex Investor Reports", SeedURL: "https://petrolimex.com.vn/bao-cao-nha-dau-tu.html", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"petrolimex.com.vn"}, Enabled: true},
		"ir-sab":           {ID: "ir-sab", Ticker: "SAB", OwnerKind: domain.SourceIssuerIR, Name: "Sabeco Financial Statements", SeedURL: "https://www.sabeco.com.vn/co-dong/bao-cao-tai-chinh/luu-tru", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"sabeco.com.vn", "www.sabeco.com.vn"}, Enabled: true},
		"ir-shb":           {ID: "ir-shb", Ticker: "SHB", OwnerKind: domain.SourceIssuerIR, Name: "SHB Financial Statements", SeedURL: "https://www.shb.com.vn/category/nha-dau-tu/bao-cao-tai-chinh/", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"shb.com.vn", "www.shb.com.vn"}, Enabled: true},
		"ir-ssb":           {ID: "ir-ssb", Ticker: "SSB", OwnerKind: domain.SourceIssuerIR, Name: "SeABank Financial Statements", SeedURL: "https://www.seabank.com.vn/nha-dau-tu/bao-cao-tai-chinh", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"seabank.com.vn", "www.seabank.com.vn"}, Enabled: true},
		"ir-ssi":           {ID: "ir-ssi", Ticker: "SSI", OwnerKind: domain.SourceIssuerIR, Name: "SSI Financial Reports", SeedURL: "https://www.ssi.com.vn/en/investor-relation/financial-report", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"ssi.com.vn", "www.ssi.com.vn"}, Enabled: true},
		"ir-stb":           {ID: "ir-stb", Ticker: "STB", OwnerKind: domain.SourceIssuerIR, Name: "Sacombank Investor Reports", SeedURL: "https://www.sacombank.com.vn/trang-chu/nha-dau-tu/bao-cao.html", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"sacombank.com.vn", "www.sacombank.com.vn"}, Enabled: true},
		"ir-tcb":           {ID: "ir-tcb", Ticker: "TCB", OwnerKind: domain.SourceIssuerIR, Name: "Techcombank VAS Financial Statements", SeedURL: "https://techcombank.com/en/investors/financial-information/financial-statements-vas", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"techcombank.com"}, Enabled: true},
		"ir-tpb":           {ID: "ir-tpb", Ticker: "TPB", OwnerKind: domain.SourceIssuerIR, Name: "TPBank Financial Statements", SeedURL: "https://tpb.vn/nha-dau-tu/bao-cao-tai-chinh", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"tpb.vn"}, Enabled: true},
		"ir-vcb":           {ID: "ir-vcb", Ticker: "VCB", OwnerKind: domain.SourceIssuerIR, Name: "Vietcombank Investor Relations", SeedURL: "https://vietcombank.com.vn/vi-VN/Nha-dau-tu", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"vietcombank.com.vn", "www.vietcombank.com.vn"}, Enabled: true},
		"ir-vhm":           {ID: "ir-vhm", Ticker: "VHM", OwnerKind: domain.SourceIssuerIR, Name: "Vinhomes Financial Statements", SeedURL: "https://vinhomes.vn/en/bao-cao-tai-chinh", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"vinhomes.vn"}, Enabled: true},
		"ir-vib":           {ID: "ir-vib", Ticker: "VIB", OwnerKind: domain.SourceIssuerIR, Name: "VIB Disclosure Archive", SeedURL: "https://www.vib.com.vn/vn/nha-dau-tu/cong-bo-thong-tin", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"vib.com.vn", "www.vib.com.vn"}, Enabled: true},
		"ir-vic":           {ID: "ir-vic", Ticker: "VIC", OwnerKind: domain.SourceIssuerIR, Name: "Vingroup Financial Statements", SeedURL: "https://vingroup.net/en/investor-relations/financial-statement", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"vingroup.net", "www.vingroup.net"}, Enabled: true},
		"ir-vjc-audited":   {ID: "ir-vjc-audited", Ticker: "VJC", OwnerKind: domain.SourceIssuerIR, Name: "Vietjet Audited Financial Statements", SeedURL: "https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-kiem-toan", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"ir.vietjetair.com"}, Enabled: true},
		"ir-vjc-quarterly": {ID: "ir-vjc-quarterly", Ticker: "VJC", OwnerKind: domain.SourceIssuerIR, Name: "Vietjet Quarterly Financial Statements", SeedURL: "https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-quy", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"ir.vietjetair.com"}, Enabled: true},
		"ir-vnm":           {ID: "ir-vnm", Ticker: "VNM", OwnerKind: domain.SourceIssuerIR, Name: "Vinamilk Financial Reports", SeedURL: "https://www.vinamilk.com.vn/en/investor/reports/financial/", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"vinamilk.com.vn", "www.vinamilk.com.vn"}, Enabled: true},
		"ir-vpb":           {ID: "ir-vpb", Ticker: "VPB", OwnerKind: domain.SourceIssuerIR, Name: "VPBank Investor Relations", SeedURL: "https://www.vpbank.com.vn/en/quan-he-nha-", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"vpbank.com.vn", "www.vpbank.com.vn"}, Enabled: true},
		"ir-vpl":           {ID: "ir-vpl", Ticker: "VPL", OwnerKind: domain.SourceIssuerIR, Name: "Vinpearl Financial Statements", SeedURL: "https://vinpearl.com/en/bao-cao-tai-chinh", AdapterKind: domain.AdapterBrowser, Cadence: weekly, AllowedArtifactHosts: []string{"vinpearl.com"}, Enabled: true},
		"ir-vre":           {ID: "ir-vre", Ticker: "VRE", OwnerKind: domain.SourceIssuerIR, Name: "Vincom Retail Financial Statements", SeedURL: "https://ir.vincom.com.vn/en/financial-statements-presentations/", AdapterKind: domain.AdapterHTML, Cadence: weekly, AllowedArtifactHosts: []string{"ir.vincom.com.vn"}, Enabled: true},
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

func TestVN30RegistryEnabledIRTickersCoverDevelopmentSnapshot(t *testing.T) {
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
	for ticker := range want {
		if !got[ticker] {
			t.Fatalf("development snapshot ticker %s has no enabled IR source; enabled=%v", ticker, sortedBoolKeys(got))
		}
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

func TestSourceRecordKeyCanonicalizesEquivalentSeedURLsWithoutConflatingQueries(t *testing.T) {
	base := domain.Source{OwnerKind: domain.SourceIssuerIR, Ticker: "HPG", Name: "HPG", SeedURL: "https://Example.com:443/ir/?b=2&a=1#fragment", AdapterKind: domain.AdapterHTML, Cadence: "weekly", AllowedArtifactHosts: []string{"example.com"}}
	equivalent := base
	equivalent.SeedURL = "https://example.com/ir/?a=1&b=2"
	if sourceRecordKey(base) != sourceRecordKey(equivalent) {
		t.Fatal("equivalent seed URL spellings produced different keys")
	}
	differentQuery := equivalent
	differentQuery.SeedURL = "https://example.com/ir?a=1&b=3"
	if sourceRecordKey(base) == sourceRecordKey(differentQuery) {
		t.Fatal("meaningfully different query values were conflated")
	}
	root, rootEquivalent := base, base
	root.SeedURL = "https://example.com"
	rootEquivalent.SeedURL = "https://EXAMPLE.com:443/"
	if sourceRecordKey(root) != sourceRecordKey(rootEquivalent) {
		t.Fatal("equivalent root/default-port seed URLs produced different keys")
	}
	slash, noSlash := base, base
	slash.SeedURL = "https://example.com/reports/"
	noSlash.SeedURL = "https://example.com/reports"
	if sourceRecordKey(slash) == sourceRecordKey(noSlash) {
		t.Fatal("non-root trailing slash was incorrectly removed")
	}
	for _, paths := range [][2]string{{"/a%2Fb", "/a/b"}, {"/a/../b", "/b"}} {
		left, right := base, base
		left.SeedURL = "https://example.com" + paths[0]
		right.SeedURL = "https://example.com" + paths[1]
		if sourceRecordKey(left) == sourceRecordKey(right) {
			t.Fatalf("distinct escaped/dot path spellings were conflated: %q and %q", paths[0], paths[1])
		}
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
