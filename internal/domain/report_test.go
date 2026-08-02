package domain

import (
	"errors"
	"testing"
	"time"
)

func TestFinancialReportKeyExcludesLanguageAndURL(t *testing.T) {
	r := FinancialReport{
		IssuerID:        "issuer-hpg",
		FiscalPeriodEnd: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC),
		PeriodKind:      PeriodAnnual,
		ReportType:      ReportFinancialStatement,
		Scope:           ScopeConsolidated,
		Assurance:       AssuranceAudited,
	}
	want := "issuer-hpg|2025-12-31|annual|financial_statement|consolidated|audited"
	if got := r.Key(); got != want {
		t.Fatalf("Key() = %q, want %q", got, want)
	}
}

func TestReportRevisionCanSupersedeOnlySameReport(t *testing.T) {
	err := ValidateSupersession(
		ReportRevision{ID: "r2", FinancialReportID: "report-a"},
		ReportRevision{ID: "r1", FinancialReportID: "report-b"},
	)
	if !errors.Is(err, ErrCrossReportSupersession) {
		t.Fatalf("got %v", err)
	}
}

func TestReportRevisionCanSupersedeSameReport(t *testing.T) {
	err := ValidateSupersession(
		ReportRevision{ID: "r2", FinancialReportID: "report-a"},
		ReportRevision{ID: "r1", FinancialReportID: "report-a"},
	)
	if err != nil {
		t.Fatalf("got %v, want nil", err)
	}
}
