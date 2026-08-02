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
	var tickers []string
	for _, source := range sources {
		if source.OwnerKind == domain.SourceIssuerIR {
			tickers = append(tickers, source.Ticker)
		}
	}
	if want := []string{"ACB", "BSR", "FPT", "HPG", "VIC"}; !reflect.DeepEqual(tickers, want) {
		t.Fatalf("tickers = %v, want %v", tickers, want)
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
