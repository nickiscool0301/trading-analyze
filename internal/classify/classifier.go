package classify

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"trading-analyze/internal/domain"
)

var ErrAmbiguous = errors.New("ambiguous financial report title")

type Result struct {
	PeriodKind   domain.PeriodKind
	FiscalYear   int
	Quarter      int
	Scope        domain.ReportScope
	Assurance    domain.Assurance
	Language     domain.Language
	RevisionKind domain.RevisionKind
}

type Classifier struct{}

func New() Classifier { return Classifier{} }

func (Classifier) Classify(c domain.Candidate) (Result, error) {
	title := normalize(c.OriginalTitle)
	result := Result{
		Language:     detectLanguage(title),
		RevisionKind: detectRevision(title),
	}
	result.PeriodKind, result.FiscalYear, result.Quarter = detectPeriod(title)
	result.Scope = detectScope(title)
	result.Assurance = detectAssurance(title, result.PeriodKind)
	if result.FiscalYear == 0 || result.PeriodKind == "" || result.Scope == "" {
		return Result{}, fmt.Errorf("%w: %q", ErrAmbiguous, c.OriginalTitle)
	}
	return result, nil
}

func normalize(title string) string {
	title = strings.ToLower(norm.NFD.String(title))
	var b strings.Builder
	for _, r := range title {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if r == 'đ' {
			r = 'd'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func detectLanguage(title string) domain.Language {
	vietnamese := containsAny(title, "bao cao", "bctc", "hop nhat", "rieng", "quy", "ban nien", "nam tai chinh", "kiem toan", "soat xet", "dinh chinh", "bo sung", "thay the")
	english := containsAny(title, "english", "financial statements", "financial report", "consolidated", "separate", "seperate", "annual", "quarter", "half year", "audited", "reviewed", "correction", "supplement", "replacement")
	switch {
	case vietnamese && english:
		return domain.LanguageBilingual
	case english:
		return domain.LanguageEnglish
	case vietnamese:
		return domain.LanguageVietnamese
	default:
		return domain.LanguageUnknown
	}
}

func detectRevision(title string) domain.RevisionKind {
	switch {
	case containsAny(title, "dinh chinh", "correction", "corrected", "erratum"):
		return domain.RevisionCorrection
	case containsAny(title, "bo sung", "supplement", "supplemented", "additional"):
		return domain.RevisionSupplement
	case containsAny(title, "thay the", "replacement", "replaced"):
		return domain.RevisionReplacement
	default:
		return domain.RevisionOriginal
	}
}

func detectPeriod(title string) (domain.PeriodKind, int, int) {
	year := detectFiscalYear(title)
	quarter := detectQuarter(title)
	if quarter != 0 {
		return domain.PeriodQuarter, year, quarter
	}
	if containsAny(title, "ban nien", "half year", "half-year", "six months", "6 months", "interim") {
		return domain.PeriodInterim, year, 0
	}
	if containsAny(title, "nam tai chinh", "annual", "year ended", "fiscal year") || hasYear(title) {
		return domain.PeriodAnnual, year, 0
	}
	return "", year, 0
}

func detectFiscalYear(title string) int {
	if match := fiscalRangePattern.FindStringSubmatch(title); len(match) == 3 {
		return atoi(match[2])
	}
	years := yearPattern.FindAllStringSubmatch(title, -1)
	if len(years) == 0 {
		return 0
	}
	return atoi(years[0][1])
}

func detectQuarter(title string) int {
	match := quarterPattern.FindStringSubmatch(title)
	if len(match) == 2 {
		return atoi(match[1])
	}
	return 0
}

func detectScope(title string) domain.ReportScope {
	consolidated := containsAny(title, "hop nhat", "hn", "consolidated")
	separate := containsAny(title, "rieng", "rl", "cong ty me", "separate", "seperate")
	switch {
	case consolidated && separate:
		return domain.ScopeCombined
	case consolidated:
		return domain.ScopeConsolidated
	case separate:
		return domain.ScopeSeparate
	default:
		return ""
	}
}

func detectAssurance(title string, period domain.PeriodKind) domain.Assurance {
	switch {
	case containsAny(title, "unaudited", "chua kiem toan"):
		return domain.AssuranceUnaudited
	case containsAny(title, "unreviewed"):
		return domain.AssuranceUnknown
	case containsAny(title, "da kiem toan", "audited", "audit"):
		return domain.AssuranceAudited
	case containsAny(title, "da soat xet", "reviewed", "review"):
		return domain.AssuranceReviewed
	case period == domain.PeriodQuarter:
		return domain.AssuranceUnaudited
	case period == domain.PeriodAnnual:
		return domain.AssuranceUnknown
	default:
		return domain.AssuranceUnknown
	}
}

var (
	fiscalRangePattern = regexp.MustCompile(`\b(20\d{2})\s+(20\d{2})\b`)
	yearPattern        = regexp.MustCompile(`\b(20\d{2})(?:\s*[-/]\s*(20\d{2}))?\b`)
	quarterPattern     = regexp.MustCompile(`\b(?:q|quy|quarter)\s*([1-4])\b`)
)

func hasYear(title string) bool { return yearPattern.MatchString(title) }

func containsAny(title string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(title, term) {
			return true
		}
	}
	return false
}

func atoi(value string) int {
	var result int
	for _, r := range value {
		result = result*10 + int(r-'0')
	}
	return result
}
