package coverage

import (
	"context"
	"errors"
	"testing"
	"time"

	"trading-analyze/internal/domain"
)

func TestBuildExpectationsCalendarYearHasOnlyFullyEndedCurrentQuarters(t *testing.T) {
	issuer := domain.Issuer{ID: "issuer", FiscalYearEndMonth: time.December, FiscalYearEndDay: 31, ExpectedScopes: []domain.ReportScope{domain.ScopeConsolidated, domain.ScopeSeparate}}
	items, err := BuildExpectations(issuer, time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 54 {
		t.Fatalf("got %d expectations, want 54", len(items))
	}
	if !containsExpectation(items, time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), domain.PeriodQuarter, 4, domain.ScopeConsolidated) ||
		!containsExpectation(items, time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), domain.PeriodAnnual, 0, domain.ScopeConsolidated) {
		t.Fatal("Q4 and annual expectations must be distinct")
	}
	if containsExpectation(items, time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), domain.PeriodQuarter, 3, domain.ScopeConsolidated) {
		t.Fatal("future quarter included")
	}
}

func TestBuildExpectationsNonCalendarYearLeapAndMonthEnd(t *testing.T) {
	issuer := domain.Issuer{ID: "issuer", FiscalYearEndMonth: time.February, FiscalYearEndDay: 29, ExpectedScopes: []domain.ReportScope{domain.ScopeConsolidated}}
	items, err := BuildExpectations(issuer, time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !containsExpectation(items, time.Date(2025, 2, 28, 0, 0, 0, 0, time.UTC), domain.PeriodAnnual, 0, domain.ScopeConsolidated) {
		t.Fatal("non-leap fiscal year did not normalize to February month end")
	}
	if !containsExpectation(items, time.Date(2025, 8, 31, 0, 0, 0, 0, time.UTC), domain.PeriodQuarter, 2, domain.ScopeConsolidated) {
		t.Fatal("quarter month end is invalid")
	}
}

func TestBuildExpectationsRejectsInvalidInput(t *testing.T) {
	issuer := domain.Issuer{ID: "issuer", FiscalYearEndMonth: time.Month(13), FiscalYearEndDay: 31, ExpectedScopes: []domain.ReportScope{domain.ScopeConsolidated}}
	if _, err := BuildExpectations(issuer, time.Now(), 0); !errors.Is(err, ErrInvalidIssuerCalendar) {
		t.Fatalf("got %v", err)
	}
	issuer.FiscalYearEndMonth = time.December
	if _, err := BuildExpectations(issuer, time.Now(), -1); !errors.Is(err, ErrInvalidCompletedYears) {
		t.Fatalf("got %v", err)
	}
}

func TestReconcileRequiresVietnameseEvidenceAndCleanObject(t *testing.T) {
	issuer := testIssuer()
	periodEnd := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	repo := &memoryRepository{snapshot: domain.UniverseSnapshot{ID: "snapshot", Canonical: true, Members: []domain.Issuer{issuer}}, gaps: map[string]domain.CoverageGap{}, reports: []reportEvidence{
		{Report: domain.FinancialReport{ID: "report", IssuerID: issuer.ID, FiscalPeriodEnd: periodEnd, PeriodKind: domain.PeriodAnnual, ReportType: domain.ReportFinancialStatement, Scope: domain.ScopeConsolidated, Assurance: domain.AssuranceAudited}, Revision: domain.ReportRevision{ID: "revision", FinancialReportID: "report", RevisionKind: domain.RevisionOriginal}, Document: domain.Document{ID: "doc", ReportRevisionID: "revision", ObjectSHA256: "sha", Language: domain.LanguageEnglish}, Object: domain.StoredObject{SHA256: "sha", ScanStatus: "clean"}, Publications: []domain.Publication{{ID: "pub", SourceID: "source", DocumentID: "doc"}}},
	}}
	got, err := New(repo).Reconcile(context.Background(), "snapshot", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.GapsByReason[domain.GapMissingVietnameseDocument] == 0 {
		t.Fatalf("summary=%+v", got)
	}
}

func TestReconcilePrefersLatestValidRevisionAndDoesNotOverwriteResolvedNotApplicable(t *testing.T) {
	issuer := testIssuer()
	end := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	repo := &memoryRepository{snapshot: domain.UniverseSnapshot{ID: "snapshot", Canonical: true, Members: []domain.Issuer{issuer}}, reports: []reportEvidence{
		{Report: annual(issuer.ID, end), Revision: domain.ReportRevision{ID: "old", FinancialReportID: "report", RevisionKind: domain.RevisionOriginal, PublishedAt: ptr(time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC))}, Document: domain.Document{ID: "old-doc", ReportRevisionID: "old", ObjectSHA256: "old-sha", Language: domain.LanguageVietnamese}, Object: domain.StoredObject{SHA256: "old-sha", ScanStatus: "clean"}, Publications: []domain.Publication{{ID: "old-pub", SourceID: "source", DocumentID: "old-doc"}}},
		{Report: annual(issuer.ID, end), Revision: domain.ReportRevision{ID: "new", FinancialReportID: "report", RevisionKind: domain.RevisionReplacement, PublishedAt: ptr(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))}, Document: domain.Document{ID: "new-doc", ReportRevisionID: "new", ObjectSHA256: "new-sha", Language: domain.LanguageVietnamese}, Object: domain.StoredObject{SHA256: "new-sha", ScanStatus: "clean"}, Publications: []domain.Publication{{ID: "new-pub", SourceID: "source", DocumentID: "new-doc"}}},
	}, gaps: map[string]domain.CoverageGap{gapKey(issuer.ID, end, domain.PeriodAnnual, domain.ScopeConsolidated, domain.AssuranceAudited): {ID: "gap", IssuerID: issuer.ID, FiscalPeriodEnd: end, PeriodKind: domain.PeriodAnnual, Scope: domain.ScopeConsolidated, Assurance: domain.AssuranceAudited, Status: domain.GapResolved, Reason: domain.GapNotApplicable}},
	}
	got, err := New(repo).Reconcile(context.Background(), "snapshot", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Verified != 0 || repo.gaps[gapKey(issuer.ID, end, domain.PeriodAnnual, domain.ScopeConsolidated, domain.AssuranceAudited)].Reason != domain.GapNotApplicable {
		t.Fatalf("summary=%+v gap=%+v", got, repo.gaps[gapKey(issuer.ID, end, domain.PeriodAnnual, domain.ScopeConsolidated, domain.AssuranceAudited)])
	}
}

func TestReconcileUsesLatestNonSupersededRevision(t *testing.T) {
	issuer := testIssuer()
	end := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	newRevisionTime := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	repo := &memoryRepository{snapshot: domain.UniverseSnapshot{ID: "snapshot", Canonical: true, Members: []domain.Issuer{issuer}}, gaps: map[string]domain.CoverageGap{}, reports: []reportEvidence{
		{Report: annual(issuer.ID, end), Revision: domain.ReportRevision{ID: "old", FinancialReportID: "report", RevisionKind: domain.RevisionOriginal, PublishedAt: ptr(time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC))}, Document: domain.Document{ID: "old-doc", ReportRevisionID: "old", ObjectSHA256: "old-sha", Language: domain.LanguageVietnamese}, Object: domain.StoredObject{SHA256: "old-sha", ScanStatus: "clean"}, Publications: []domain.Publication{{ID: "old-pub", DocumentID: "old-doc"}}},
		{Report: annual(issuer.ID, end), Revision: domain.ReportRevision{ID: "new", FinancialReportID: "report", RevisionKind: domain.RevisionReplacement, PublishedAt: &newRevisionTime, SupersedesRevisionID: "old"}, Document: domain.Document{ID: "new-doc", ReportRevisionID: "new", ObjectSHA256: "new-sha", Language: domain.LanguageEnglish}, Object: domain.StoredObject{SHA256: "new-sha", ScanStatus: "clean"}, Publications: []domain.Publication{{ID: "new-pub", DocumentID: "new-doc"}}},
	}}
	got, err := New(repo).Reconcile(context.Background(), "snapshot", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Verified != 0 || got.GapsByReason[domain.GapMissingVietnameseDocument] == 0 {
		t.Fatalf("summary=%+v", got)
	}
}

func TestReconcileReviewPrecedenceIsDeterministic(t *testing.T) {
	issuer := testIssuer()
	end := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	expectationGap := domain.CoverageGap{ID: "gap", IssuerID: issuer.ID, FiscalPeriodEnd: end, PeriodKind: domain.PeriodAnnual, Scope: domain.ScopeConsolidated, Assurance: domain.AssuranceAudited, Status: domain.GapOpen, Reason: domain.GapMissingReport}
	repo := &memoryRepository{snapshot: domain.UniverseSnapshot{ID: "snapshot", Canonical: true, Members: []domain.Issuer{issuer}}, gaps: map[string]domain.CoverageGap{gapKey(issuer.ID, end, domain.PeriodAnnual, domain.ScopeConsolidated, domain.AssuranceAudited): expectationGap}, reviews: []domain.ReviewCase{{ID: "z", IssuerID: issuer.ID, CoverageGapID: "gap", Kind: domain.ReviewAmbiguousClassification, Status: domain.ReviewOpen}, {ID: "a", IssuerID: issuer.ID, CoverageGapID: "gap", Kind: domain.ReviewInvalidDocument, Status: domain.ReviewOpen}}}
	got, err := New(repo).Reconcile(context.Background(), "snapshot", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.GapsByReason[domain.GapInvalidDocument] != 1 {
		t.Fatalf("summary=%+v", got)
	}
}

func testIssuer() domain.Issuer {
	return domain.Issuer{ID: "issuer", FiscalYearEndMonth: time.December, FiscalYearEndDay: 31, ExpectedScopes: []domain.ReportScope{domain.ScopeConsolidated}}
}
func annual(issuer string, end time.Time) domain.FinancialReport {
	return domain.FinancialReport{ID: "report", IssuerID: issuer, FiscalPeriodEnd: end, PeriodKind: domain.PeriodAnnual, ReportType: domain.ReportFinancialStatement, Scope: domain.ScopeConsolidated, Assurance: domain.AssuranceAudited}
}
func ptr(t time.Time) *time.Time { return &t }
func containsExpectation(items []Expectation, end time.Time, period domain.PeriodKind, quarter int, scope domain.ReportScope) bool {
	for _, item := range items {
		if item.FiscalPeriodEnd.Equal(end) && item.PeriodKind == period && item.Quarter == quarter && item.Scope == scope {
			return true
		}
	}
	return false
}

type reportEvidence = ReportEvidence
type memoryRepository struct {
	snapshot domain.UniverseSnapshot
	reports  []reportEvidence
	reviews  []domain.ReviewCase
	gaps     map[string]domain.CoverageGap
}

func (r *memoryRepository) LoadCoverage(ctx context.Context, id string, _ time.Time) (SnapshotData, error) {
	if err := ctx.Err(); err != nil {
		return SnapshotData{}, err
	}
	if id != r.snapshot.ID {
		return SnapshotData{}, ErrSnapshotNotCanonical
	}
	return SnapshotData{Snapshot: r.snapshot, Evidence: r.reports, Reviews: r.reviews, Gaps: mapsToGaps(r.gaps)}, nil
}
func (r *memoryRepository) ApplyCoverage(ctx context.Context, transitions []Transition) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	next := make(map[string]domain.CoverageGap, len(r.gaps)+len(transitions))
	for k, v := range r.gaps {
		next[k] = v
	}
	for _, transition := range transitions {
		key := expectationKey(transition.Expectation)
		prior := next[key]
		if prior.Status == domain.GapResolved && prior.Reason == domain.GapNotApplicable {
			continue
		}
		next[key] = domain.CoverageGap{ID: prior.ID, IssuerID: transition.Expectation.IssuerID, FiscalPeriodEnd: transition.Expectation.FiscalPeriodEnd, PeriodKind: transition.Expectation.PeriodKind, Scope: transition.Expectation.Scope, Assurance: transition.Expectation.Assurance, Status: transition.Status, Reason: transition.Reason}
	}
	r.gaps = next
	return nil
}
func mapsToGaps(values map[string]domain.CoverageGap) []domain.CoverageGap {
	out := make([]domain.CoverageGap, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}
