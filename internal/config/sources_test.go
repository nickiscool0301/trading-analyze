package config

import (
	"errors"
	"reflect"
	"testing"

	"trading-analyze/internal/domain"
)

func TestLoadPilotSources(t *testing.T) {
	sources, err := LoadSources("../../configs/sources.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Source{
		{ID: "hose-disclosures", OwnerKind: domain.SourceExchange, Name: "HOSE issuer disclosures", SeedURL: "https://www.hsx.vn/vi/quy-dinh-hose/cong-bo-thong-tin", AdapterKind: domain.AdapterHOSEDisclosures, Cadence: "daily", AllowedArtifactHosts: []string{"staticfile.hsx.vn"}, Enabled: true},
		{ID: "ir-acb", Ticker: "ACB", OwnerKind: domain.SourceIssuerIR, Name: "ACB Investor Relations", SeedURL: "https://acb.com.vn/nha-dau-tu", AdapterKind: domain.AdapterBrowser, Cadence: "weekly", AllowedArtifactHosts: []string{"acb.com.vn"}, Enabled: true},
		{ID: "ir-bsr", Ticker: "BSR", OwnerKind: domain.SourceIssuerIR, Name: "BSR Financial Statements", SeedURL: "https://bsr.com.vn/bao-cao-tai-chinh", AdapterKind: domain.AdapterHTML, Cadence: "weekly", AllowedArtifactHosts: []string{"bsr.com.vn"}, Enabled: true},
		{ID: "ir-fpt", Ticker: "FPT", OwnerKind: domain.SourceIssuerIR, Name: "FPT Financial Reports", SeedURL: "https://fpt.com/en/ir/report?tab=3", AdapterKind: domain.AdapterBrowser, Cadence: "weekly", AllowedArtifactHosts: []string{"fpt.com"}, Enabled: true},
		{ID: "ir-hpg", Ticker: "HPG", OwnerKind: domain.SourceIssuerIR, Name: "Hoa Phat Financial Statements", SeedURL: "https://www.hoaphat.com.vn/quan-he-co-dong/bao-cao-tai-chinh", AdapterKind: domain.AdapterHTML, Cadence: "weekly", AllowedArtifactHosts: []string{"hoaphat.com.vn", "www.hoaphat.com.vn"}, Enabled: true},
		{ID: "ir-vic", Ticker: "VIC", OwnerKind: domain.SourceIssuerIR, Name: "Vingroup Financial Statements", SeedURL: "https://vingroup.net/en/investor-relations/financial-statement", AdapterKind: domain.AdapterBrowser, Cadence: "weekly", AllowedArtifactHosts: []string{"vingroup.net", "www.vingroup.net"}, Enabled: true},
	}
	if !reflect.DeepEqual(sources, want) {
		t.Fatalf("sources = %#v, want %#v", sources, want)
	}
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

func TestLoadSourcesRejectsDuplicateIssuerTickerAndTrailingDocument(t *testing.T) {
	duplicate := []byte("sources:\n- id: a\n  ticker: HPG\n  owner_kind: issuer_ir\n  name: A\n  seed_url: https://hpg.vn/ir\n  adapter_kind: html\n  cadence: weekly\n  allowed_artifact_hosts: [hpg.vn]\n- id: b\n  ticker: hpg\n  owner_kind: issuer_ir\n  name: B\n  seed_url: https://other.vn/ir\n  adapter_kind: html\n  cadence: weekly\n  allowed_artifact_hosts: [other.vn]\n")
	if _, err := decodeSources(duplicate); !errors.Is(err, ErrDuplicateTicker) {
		t.Fatalf("duplicate ticker error = %v", err)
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
