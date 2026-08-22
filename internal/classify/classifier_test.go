package classify

import (
	"errors"
	"testing"

	"trading-analyze/internal/domain"
)

func TestClassifyVietnameseTitles(t *testing.T) {
	tests := []struct {
		name       string
		title      string
		period     domain.PeriodKind
		fiscalYear int
		quarter    int
		scope      domain.ReportScope
		assurance  domain.Assurance
		language   domain.Language
		revision   domain.RevisionKind
	}{
		{
			name:   "quarter consolidated",
			title:  "BCTC hop nhat Quy 1 nam 2025",
			period: domain.PeriodQuarter, fiscalYear: 2025, quarter: 1,
			scope: domain.ScopeConsolidated, assurance: domain.AssuranceUnaudited,
			language: domain.LanguageVietnamese, revision: domain.RevisionOriginal,
		},
		{
			name:   "audited separate annual",
			title:  "Bao cao tai chinh rieng nam 2024 da kiem toan",
			period: domain.PeriodAnnual, fiscalYear: 2024,
			scope: domain.ScopeSeparate, assurance: domain.AssuranceAudited,
			language: domain.LanguageVietnamese, revision: domain.RevisionOriginal,
		},
		{
			name:   "reviewed consolidated interim",
			title:  "BCTC hop nhat ban nien 2025 da soat xet",
			period: domain.PeriodInterim, fiscalYear: 2025,
			scope: domain.ScopeConsolidated, assurance: domain.AssuranceReviewed,
			language: domain.LanguageVietnamese, revision: domain.RevisionOriginal,
		},
		{
			name:   "corrected quarter",
			title:  "Dinh chinh BCTC hop nhat Quy 2 nam 2025",
			period: domain.PeriodQuarter, fiscalYear: 2025, quarter: 2,
			scope: domain.ScopeConsolidated, assurance: domain.AssuranceUnaudited,
			language: domain.LanguageVietnamese, revision: domain.RevisionCorrection,
		},
		{
			name:   "remaining quarter",
			title:  "BCTC hop nhat Quy 4 nam 2025",
			period: domain.PeriodQuarter, fiscalYear: 2025, quarter: 4,
			scope: domain.ScopeConsolidated, assurance: domain.AssuranceUnaudited,
			language: domain.LanguageVietnamese, revision: domain.RevisionOriginal,
		},
		{
			name:   "supplemented annual",
			title:  "Bo sung bao cao tai chinh rieng nam 2024",
			period: domain.PeriodAnnual, fiscalYear: 2024,
			scope: domain.ScopeSeparate, assurance: domain.AssuranceUnknown,
			language: domain.LanguageVietnamese, revision: domain.RevisionSupplement,
		},
		{
			name:   "replacement annual",
			title:  "Thay the BCTC hop nhat nam 2024 da kiem toan",
			period: domain.PeriodAnnual, fiscalYear: 2024,
			scope: domain.ScopeConsolidated, assurance: domain.AssuranceAudited,
			language: domain.LanguageVietnamese, revision: domain.RevisionReplacement,
		},
		{
			name:   "non calendar fiscal year",
			title:  "BCTC hop nhat nam tai chinh 2024-2025",
			period: domain.PeriodAnnual, fiscalYear: 2025,
			scope: domain.ScopeConsolidated, assurance: domain.AssuranceUnknown,
			language: domain.LanguageVietnamese, revision: domain.RevisionOriginal,
		},
		{
			name:   "english",
			title:  "Consolidated financial statements for Q1 2025",
			period: domain.PeriodQuarter, fiscalYear: 2025, quarter: 1,
			scope: domain.ScopeConsolidated, assurance: domain.AssuranceUnaudited,
			language: domain.LanguageEnglish, revision: domain.RevisionOriginal,
		},
		{
			name:   "bilingual",
			title:  "BCTC hop nhat Quy 1 nam 2025 / Consolidated financial statements Q1 2025",
			period: domain.PeriodQuarter, fiscalYear: 2025, quarter: 1,
			scope: domain.ScopeConsolidated, assurance: domain.AssuranceUnaudited,
			language: domain.LanguageBilingual, revision: domain.RevisionOriginal,
		},
		{
			name:   "HOSE consolidated alias",
			title:  "BCTC HN Quy 2 nam 2025",
			period: domain.PeriodQuarter, fiscalYear: 2025, quarter: 2,
			scope: domain.ScopeConsolidated, assurance: domain.AssuranceUnaudited,
			language: domain.LanguageVietnamese, revision: domain.RevisionOriginal,
		},
		{
			name:   "HOSE separate alias",
			title:  "DGC BCTC RL Quy 1 nam 2025",
			period: domain.PeriodQuarter, fiscalYear: 2025, quarter: 1,
			scope: domain.ScopeSeparate, assurance: domain.AssuranceUnaudited,
			language: domain.LanguageVietnamese, revision: domain.RevisionOriginal,
		},
		{
			name:   "company parent alias",
			title:  "DGC BCTC Cong ty me Q1 2025",
			period: domain.PeriodQuarter, fiscalYear: 2025, quarter: 1,
			scope: domain.ScopeSeparate, assurance: domain.AssuranceUnaudited,
			language: domain.LanguageVietnamese, revision: domain.RevisionOriginal,
		},
		{
			name:   "common English typo",
			title:  "Seperate FS Q1 2025",
			period: domain.PeriodQuarter, fiscalYear: 2025, quarter: 1,
			scope: domain.ScopeSeparate, assurance: domain.AssuranceUnaudited,
			language: domain.LanguageEnglish, revision: domain.RevisionOriginal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := New().Classify(domain.Candidate{OriginalTitle: tt.title})
			if err != nil {
				t.Fatalf("%q: %v", tt.title, err)
			}
			if result.PeriodKind != tt.period || result.FiscalYear != tt.fiscalYear || result.Quarter != tt.quarter || result.Scope != tt.scope || result.Assurance != tt.assurance || result.Language != tt.language || result.RevisionKind != tt.revision {
				t.Fatalf("%q: %+v", tt.title, result)
			}
		})
	}
}

func TestClassifyPreservesCandidateOriginalTitle(t *testing.T) {
	candidate := domain.Candidate{OriginalTitle: "BCTC hợp nhất Quý 1 năm 2025"}
	original := candidate.OriginalTitle

	if _, err := New().Classify(candidate); err != nil {
		t.Fatal(err)
	}
	if candidate.OriginalTitle != original {
		t.Fatalf("OriginalTitle changed to %q", candidate.OriginalTitle)
	}
}

func TestClassifyRejectsMissingPeriod(t *testing.T) {
	_, err := New().Classify(domain.Candidate{OriginalTitle: "Bao cao tai chinh"})
	if !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("got %v", err)
	}
}

func TestClassifyEnglishNegativeAssurance(t *testing.T) {
	tests := []struct {
		name      string
		title     string
		assurance domain.Assurance
	}{
		{
			name:      "unaudited is not audited",
			title:     "Unaudited annual consolidated financial statements 2024",
			assurance: domain.AssuranceUnaudited,
		},
		{
			name:      "unreviewed is not reviewed",
			title:     "Unreviewed annual consolidated financial statements 2024",
			assurance: domain.AssuranceUnknown,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := New().Classify(domain.Candidate{OriginalTitle: tt.title})
			if err != nil {
				t.Fatal(err)
			}
			if result.Assurance != tt.assurance {
				t.Fatalf("Assurance = %q, want %q", result.Assurance, tt.assurance)
			}
		})
	}
}
