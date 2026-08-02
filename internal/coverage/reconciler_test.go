package coverage

import (
	"context"
	"errors"
	"sync"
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
	for _, invalidDay := range []int{31} {
		issuer.FiscalYearEndMonth, issuer.FiscalYearEndDay = time.February, invalidDay
		if _, err := BuildExpectations(issuer, time.Now(), 0); !errors.Is(err, ErrInvalidIssuerCalendar) {
			t.Fatalf("February %d: got %v", invalidDay, err)
		}
		issuer.FiscalYearEndMonth = time.April
		if _, err := BuildExpectations(issuer, time.Now(), 0); !errors.Is(err, ErrInvalidIssuerCalendar) {
			t.Fatalf("April %d: got %v", invalidDay, err)
		}
	}
	issuer.FiscalYearEndMonth, issuer.FiscalYearEndDay = time.February, 29
	if _, err := BuildExpectations(issuer, time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC), 0); err != nil {
		t.Fatalf("leap-compatible February 29: %v", err)
	}
}

func TestNormalizeAsOfUsesUTCBusinessDate(t *testing.T) {
	instant := time.Date(2026, 1, 1, 0, 30, 0, 0, time.FixedZone("ICT", 7*60*60))
	if got := NormalizeAsOf(instant); !got.Equal(time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %s", got)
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

func TestReconcileSelectedRevisionChecksAnyDocumentAndRejectsCrossIssuerIssuerIR(t *testing.T) {
	issuer := testIssuer()
	end := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	newRevision := ReportEvidence{Report: annual(issuer.ID, end), Revision: domain.ReportRevision{ID: "new", FinancialReportID: "report", RevisionKind: domain.RevisionReplacement, PublishedAt: ptr(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)), SupersedesRevisionID: "old"}, Documents: []DocumentEvidence{
		{Document: domain.Document{ID: "english", ReportRevisionID: "new", ObjectSHA256: "english-sha", Language: domain.LanguageEnglish}, Object: domain.StoredObject{SHA256: "english-sha", ScanStatus: "clean"}, Publications: []PublicationEvidence{{Publication: domain.Publication{ID: "english-pub"}, SourceKind: domain.SourceIssuerIR, SourceIssuer: issuer.ID}}},
		{Document: domain.Document{ID: "cross-issuer", ReportRevisionID: "new", ObjectSHA256: "cross-sha", Language: domain.LanguageVietnamese}, Object: domain.StoredObject{SHA256: "cross-sha", ScanStatus: "clean"}, Publications: []PublicationEvidence{{Publication: domain.Publication{ID: "cross-pub"}, SourceKind: domain.SourceIssuerIR, SourceIssuer: "other-issuer"}}},
		{Document: domain.Document{ID: "valid", ReportRevisionID: "new", ObjectSHA256: "valid-sha", Language: domain.LanguageBilingual}, Object: domain.StoredObject{SHA256: "valid-sha", ScanStatus: "clean"}, Publications: []PublicationEvidence{{Publication: domain.Publication{ID: "valid-pub"}, SourceKind: domain.SourceExchange}}},
	}}
	crossIssuerOnly := newRevision
	crossIssuerOnly.Documents = newRevision.Documents[1:2]
	if evidenceVerified(crossIssuerOnly, domain.LanguageVietnamese) {
		t.Fatal("cross-issuer issuer IR publication verified the report")
	}
	repo := &memoryRepository{snapshot: domain.UniverseSnapshot{ID: "snapshot", Canonical: true, Members: []domain.Issuer{issuer}}, gaps: map[string]domain.CoverageGap{}, reports: []reportEvidence{newRevision}}
	got, err := New(repo).Reconcile(context.Background(), "snapshot", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Verified != 1 {
		t.Fatalf("summary=%+v", got)
	}
}

func TestReconcileReviewRequiresExactExpectationLink(t *testing.T) {
	issuer := testIssuer()
	end := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	repo := &memoryRepository{snapshot: domain.UniverseSnapshot{ID: "snapshot", Canonical: true, Members: []domain.Issuer{issuer}}, gaps: map[string]domain.CoverageGap{}, reviews: []domain.ReviewCase{{ID: "blanket", IssuerID: issuer.ID, Kind: domain.ReviewAccessBlocked, Status: domain.ReviewOpen}, {ID: "exact", IssuerID: issuer.ID, Kind: domain.ReviewInvalidDocument, Status: domain.ReviewOpen, Details: map[string]any{"issuer_id": issuer.ID, "fiscal_period_end": end.Format("2006-01-02"), "period_kind": string(domain.PeriodAnnual), "scope": string(domain.ScopeConsolidated), "assurance": string(domain.AssuranceAudited)}}}}
	got, err := New(repo).Reconcile(context.Background(), "snapshot", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.GapsByReason[domain.GapInvalidDocument] != 1 || got.GapsByReason[domain.GapBlockedSource] != 0 {
		t.Fatalf("summary=%+v", got)
	}
}

func TestCandidateReviewCannotCrossIssuer(t *testing.T) {
	issuer := testIssuer()
	end := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	repo := &memoryRepository{snapshot: domain.UniverseSnapshot{ID: "snapshot", Canonical: true, Members: []domain.Issuer{issuer}}, gaps: map[string]domain.CoverageGap{}, candidates: []domain.Candidate{{ID: "other-candidate", IssuerID: "other-issuer", SourceID: "other-source"}}, reviews: []domain.ReviewCase{{ID: "review", IssuerID: issuer.ID, CandidateID: "other-candidate", Kind: domain.ReviewInvalidDocument, Status: domain.ReviewOpen, Details: exactDetails(issuer.ID, end)}}}
	got, err := New(repo).Reconcile(context.Background(), "snapshot", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.GapsByReason[domain.GapInvalidDocument] != 0 || got.GapsByReason[domain.GapMissingReport] == 0 {
		t.Fatalf("summary=%+v", got)
	}
}

func TestVerificationRejectsDocumentObjectSHAMismatch(t *testing.T) {
	issuer := testIssuer()
	end := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	evidence := ReportEvidence{Report: annual(issuer.ID, end), Revision: domain.ReportRevision{ID: "revision", FinancialReportID: "report"}, Documents: []DocumentEvidence{{Document: domain.Document{ID: "doc", ReportRevisionID: "revision", ObjectSHA256: "document-sha", Language: domain.LanguageVietnamese}, Object: domain.StoredObject{SHA256: "stored-sha", ScanStatus: "clean"}, Publications: []PublicationEvidence{{SourceKind: domain.SourceExchange}}}}}
	if evidenceVerified(evidence, domain.LanguageVietnamese) {
		t.Fatal("mismatched document/object SHA verified")
	}
}

func TestConcurrentReconcilesUseAtomicMemoryBoundary(t *testing.T) {
	repo := &memoryRepository{snapshot: domain.UniverseSnapshot{ID: "snapshot", Canonical: true, Members: []domain.Issuer{testIssuer()}}, gaps: map[string]domain.CoverageGap{}}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := New(repo).Reconcile(context.Background(), "snapshot", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), 1); err != nil {
				t.Errorf("reconcile: %v", err)
			}
		}()
	}
	wg.Wait()
	if len(repo.gaps) != 5 {
		t.Fatalf("gaps=%d, want 5", len(repo.gaps))
	}
}

func testIssuer() domain.Issuer {
	return domain.Issuer{ID: "issuer", FiscalYearEndMonth: time.December, FiscalYearEndDay: 31, ExpectedScopes: []domain.ReportScope{domain.ScopeConsolidated}}
}
func annual(issuer string, end time.Time) domain.FinancialReport {
	return domain.FinancialReport{ID: "report", IssuerID: issuer, FiscalPeriodEnd: end, PeriodKind: domain.PeriodAnnual, ReportType: domain.ReportFinancialStatement, Scope: domain.ScopeConsolidated, Assurance: domain.AssuranceAudited}
}
func exactDetails(issuer string, end time.Time) map[string]any {
	return map[string]any{"issuer_id": issuer, "fiscal_period_end": end.Format("2006-01-02"), "period_kind": string(domain.PeriodAnnual), "scope": string(domain.ScopeConsolidated), "assurance": string(domain.AssuranceAudited)}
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
	mu         sync.Mutex
	snapshot   domain.UniverseSnapshot
	reports    []reportEvidence
	reviews    []domain.ReviewCase
	candidates []domain.Candidate
	gaps       map[string]domain.CoverageGap
}

func (r *memoryRepository) LoadCoverage(ctx context.Context, id string, _ time.Time) (SnapshotData, error) {
	if err := ctx.Err(); err != nil {
		return SnapshotData{}, err
	}
	if id != r.snapshot.ID {
		return SnapshotData{}, ErrSnapshotNotCanonical
	}
	return SnapshotData{Snapshot: r.snapshot, Evidence: r.reports, Candidates: r.candidates, Reviews: r.reviews, Gaps: mapsToGaps(r.gaps)}, nil
}
func (r *memoryRepository) ReconcileCoverage(ctx context.Context, id string, asOf time.Time, plan func(SnapshotData) (Summary, []Transition, error)) (Summary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	data, err := r.LoadCoverage(ctx, id, asOf)
	if err != nil {
		return Summary{}, err
	}
	summary, transitions, err := plan(data)
	if err != nil {
		return Summary{}, err
	}
	if err := r.applyCoverageLocked(ctx, transitions); err != nil {
		return Summary{}, err
	}
	return summary, nil
}
func (r *memoryRepository) ApplyCoverage(ctx context.Context, transitions []Transition) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.applyCoverageLocked(ctx, transitions)
}
func (r *memoryRepository) applyCoverageLocked(ctx context.Context, transitions []Transition) error {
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
