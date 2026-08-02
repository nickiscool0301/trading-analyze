package coverage

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"trading-analyze/internal/domain"
)

var (
	ErrInvalidCompletedYears = errors.New("completed years must be non-negative")
	ErrInvalidIssuerCalendar = errors.New("issuer fiscal calendar is invalid")
	ErrInvalidIssuerScopes   = errors.New("issuer expected scopes are invalid")
)

type Expectation struct {
	IssuerID         string
	FiscalPeriodEnd  time.Time
	PeriodKind       domain.PeriodKind
	Quarter          int
	Scope            domain.ReportScope
	Assurance        domain.Assurance
	RequiredLanguage domain.Language
}

func BuildExpectations(issuer domain.Issuer, asOf time.Time, completedYears int) ([]Expectation, error) {
	if completedYears < 0 {
		return nil, ErrInvalidCompletedYears
	}
	if issuer.ID == "" || issuer.FiscalYearEndMonth < time.January || issuer.FiscalYearEndMonth > time.December || issuer.FiscalYearEndDay < 1 || issuer.FiscalYearEndDay > daysInMonth(2000, issuer.FiscalYearEndMonth) {
		return nil, ErrInvalidIssuerCalendar
	}
	scopes := append([]domain.ReportScope(nil), issuer.ExpectedScopes...)
	if len(scopes) == 0 {
		return nil, ErrInvalidIssuerScopes
	}
	seen := make(map[domain.ReportScope]struct{}, len(scopes))
	for _, scope := range scopes {
		if scope != domain.ScopeConsolidated && scope != domain.ScopeSeparate && scope != domain.ScopeCombined {
			return nil, fmt.Errorf("%w: %q", ErrInvalidIssuerScopes, scope)
		}
		if _, ok := seen[scope]; ok {
			return nil, fmt.Errorf("%w: duplicate %q", ErrInvalidIssuerScopes, scope)
		}
		seen[scope] = struct{}{}
	}
	sort.Slice(scopes, func(i, j int) bool { return scopes[i] < scopes[j] })
	asOf = NormalizeAsOf(asOf)
	currentEnd := nextFiscalEnd(issuer, asOf)
	items := make([]Expectation, 0, completedYears*len(scopes)*5+4*len(scopes))
	for i := completedYears; i >= 1; i-- {
		end := fiscalEndForYear(issuer, currentEnd.Year()-i)
		appendFiscalYear(&items, issuer, end, scopes)
	}
	for quarter, end := range quarterEnds(issuer, currentEnd) {
		if !end.After(asOf) {
			appendQuarter(&items, issuer, end, quarter, scopes)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if !a.FiscalPeriodEnd.Equal(b.FiscalPeriodEnd) {
			return a.FiscalPeriodEnd.Before(b.FiscalPeriodEnd)
		}
		if a.PeriodKind != b.PeriodKind {
			return a.PeriodKind < b.PeriodKind
		}
		if a.Scope != b.Scope {
			return a.Scope < b.Scope
		}
		return a.Quarter < b.Quarter
	})
	return items, nil
}

func appendFiscalYear(items *[]Expectation, issuer domain.Issuer, end time.Time, scopes []domain.ReportScope) {
	for quarter, quarterEnd := range quarterEnds(issuer, end) {
		appendQuarter(items, issuer, quarterEnd, quarter, scopes)
	}
	for _, scope := range scopes {
		*items = append(*items, Expectation{IssuerID: issuer.ID, FiscalPeriodEnd: end, PeriodKind: domain.PeriodAnnual, Scope: scope, Assurance: domain.AssuranceAudited, RequiredLanguage: domain.LanguageVietnamese})
	}
}

func appendQuarter(items *[]Expectation, issuer domain.Issuer, end time.Time, quarter int, scopes []domain.ReportScope) {
	for _, scope := range scopes {
		*items = append(*items, Expectation{IssuerID: issuer.ID, FiscalPeriodEnd: end, PeriodKind: domain.PeriodQuarter, Quarter: quarter, Scope: scope, Assurance: domain.AssuranceUnaudited, RequiredLanguage: domain.LanguageVietnamese})
	}
}

func quarterEnds(issuer domain.Issuer, fiscalEnd time.Time) map[int]time.Time {
	return map[int]time.Time{1: addMonthsEnd(fiscalEnd, -9), 2: addMonthsEnd(fiscalEnd, -6), 3: addMonthsEnd(fiscalEnd, -3), 4: fiscalEnd}
}

func fiscalEndForYear(issuer domain.Issuer, year int) time.Time {
	return monthEnd(year, issuer.FiscalYearEndMonth, issuer.FiscalYearEndDay)
}
func nextFiscalEnd(issuer domain.Issuer, asOf time.Time) time.Time {
	end := fiscalEndForYear(issuer, asOf.Year())
	if end.Before(dateOnly(asOf)) {
		end = fiscalEndForYear(issuer, asOf.Year()+1)
	}
	return end
}
func monthEnd(year int, month time.Month, requestedDay int) time.Time {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if requestedDay > last {
		requestedDay = last
	}
	return time.Date(year, month, requestedDay, 0, 0, 0, 0, time.UTC)
}
func addMonthsEnd(value time.Time, months int) time.Time {
	target := time.Date(value.Year(), value.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	day := value.Day()
	if value.Day() == time.Date(value.Year(), value.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day() {
		day = 31
	}
	return monthEnd(target.Year(), target.Month(), day)
}

// NormalizeAsOf defines the reconciliation business calendar as UTC dates.
// Callers may provide any location; the instant is converted to UTC before its date is taken.
func NormalizeAsOf(value time.Time) time.Time {
	y, m, d := value.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func dateOnly(value time.Time) time.Time { return NormalizeAsOf(value) }

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
