package coverage

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"trading-analyze/internal/domain"
)

var (
	ErrSnapshotNotCanonical = errors.New("universe snapshot is not active canonical snapshot")
	ErrSnapshotMembership   = errors.New("issuer is not a member of snapshot as of reconciliation time")
)

type ReportEvidence struct {
	Report       domain.FinancialReport
	Revision     domain.ReportRevision
	Document     domain.Document
	Object       domain.StoredObject
	Publications []domain.Publication
}

type SnapshotData struct {
	Snapshot domain.UniverseSnapshot
	Evidence []ReportEvidence
	Reviews  []domain.ReviewCase
	Gaps     []domain.CoverageGap
}

type Transition struct {
	Expectation Expectation
	Status      domain.GapStatus
	Reason      domain.GapReason
}

type Repository interface {
	LoadCoverage(ctx context.Context, snapshotID string, asOf time.Time) (SnapshotData, error)
	ApplyCoverage(ctx context.Context, transitions []Transition) error
}

type Summary struct {
	Expectations int
	Verified     int
	Open         int
	Resolved     int
	GapsByReason map[domain.GapReason]int
}

type Reconciler struct{ repo Repository }

func New(repo Repository) *Reconciler { return &Reconciler{repo: repo} }

func (r *Reconciler) Reconcile(ctx context.Context, snapshotID string, asOf time.Time, completedYears int) (Summary, error) {
	if err := ctx.Err(); err != nil {
		return Summary{}, err
	}
	data, err := r.repo.LoadCoverage(ctx, snapshotID, asOf)
	if err != nil {
		return Summary{}, err
	}
	if !data.Snapshot.Canonical || data.Snapshot.ID != snapshotID {
		return Summary{}, ErrSnapshotNotCanonical
	}
	transitions := make([]Transition, 0)
	summary := Summary{GapsByReason: make(map[domain.GapReason]int)}
	for _, issuer := range sortedMembers(data.Snapshot.Members) {
		items, err := BuildExpectations(issuer, asOf, completedYears)
		if err != nil {
			return Summary{}, err
		}
		summary.Expectations += len(items)
		for _, expectation := range items {
			if err := ctx.Err(); err != nil {
				return Summary{}, err
			}
			transition, verified := resolveExpectation(expectation, data)
			transitions = append(transitions, transition)
			if verified {
				summary.Verified++
			}
			if transition.Status == domain.GapOpen {
				summary.Open++
				summary.GapsByReason[transition.Reason]++
			} else {
				summary.Resolved++
			}
		}
	}
	if err := r.repo.ApplyCoverage(ctx, transitions); err != nil {
		return Summary{}, err
	}
	return summary, nil
}

func resolveExpectation(expectation Expectation, data SnapshotData) (Transition, bool) {
	key := expectationKey(expectation)
	for _, gap := range data.Gaps {
		if gapKey(gap.IssuerID, gap.FiscalPeriodEnd, gap.PeriodKind, gap.Scope, gap.Assurance) == key && gap.Status == domain.GapResolved && gap.Reason == domain.GapNotApplicable {
			return Transition{Expectation: expectation, Status: domain.GapResolved, Reason: domain.GapNotApplicable}, false
		}
	}
	var candidates []ReportEvidence
	for _, evidence := range data.Evidence {
		if evidence.Report.IssuerID == expectation.IssuerID && evidence.Report.FiscalPeriodEnd.Equal(expectation.FiscalPeriodEnd) && evidence.Report.PeriodKind == expectation.PeriodKind && evidence.Report.ReportType == domain.ReportFinancialStatement && evidence.Report.Scope == expectation.Scope && evidence.Report.Assurance == expectation.Assurance {
			candidates = append(candidates, evidence)
		}
	}
	if evidenceVerified(candidates, expectation.RequiredLanguage) {
		return Transition{Expectation: expectation, Status: domain.GapResolved}, true
	}
	if reason, ok := reviewReason(expectation, data.Reviews, data.Gaps); ok {
		return Transition{Expectation: expectation, Status: domain.GapOpen, Reason: reason}, false
	}
	if len(candidates) == 0 {
		return Transition{Expectation: expectation, Status: domain.GapOpen, Reason: domain.GapMissingReport}, false
	}
	return Transition{Expectation: expectation, Status: domain.GapOpen, Reason: domain.GapMissingVietnameseDocument}, false
}

func evidenceVerified(candidates []ReportEvidence, required domain.Language) bool {
	if required != domain.LanguageVietnamese && required != domain.LanguageBilingual {
		return false
	}
	superseded := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		if candidate.Revision.SupersedesRevisionID != "" {
			superseded[candidate.Revision.SupersedesRevisionID] = struct{}{}
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i].Revision.PublishedAt, candidates[j].Revision.PublishedAt
		if left == nil && right == nil {
			return candidates[i].Revision.ID > candidates[j].Revision.ID
		}
		if left == nil {
			return false
		}
		if right == nil {
			return true
		}
		if !left.Equal(*right) {
			return left.After(*right)
		}
		return candidates[i].Revision.ID > candidates[j].Revision.ID
	})
	for _, candidate := range candidates {
		if _, isSuperseded := superseded[candidate.Revision.ID]; isSuperseded {
			continue
		}
		return candidate.Object.ScanStatus == "clean" && (candidate.Document.Language == domain.LanguageVietnamese || candidate.Document.Language == domain.LanguageBilingual) && candidate.Document.ReportRevisionID == candidate.Revision.ID && candidate.Revision.FinancialReportID == candidate.Report.ID && len(candidate.Publications) > 0
	}
	return false
}

func reviewReason(expectation Expectation, reviews []domain.ReviewCase, gaps []domain.CoverageGap) (domain.GapReason, bool) {
	precedence := map[domain.ReviewKind]int{domain.ReviewAccessBlocked: 1, domain.ReviewSourceDrift: 1, domain.ReviewInvalidDocument: 2, domain.ReviewAmbiguousClassification: 3, domain.ReviewRevisionConflict: 4, domain.ReviewCoverageGap: 5}
	best := domain.ReviewCase{}
	bestRank := 999
	for _, review := range reviews {
		if review.Status != domain.ReviewOpen || review.IssuerID != expectation.IssuerID {
			continue
		}
		if review.CoverageGapID != "" && !matchesReviewGap(review.CoverageGapID, expectation, gaps) {
			continue
		}
		rank, ok := precedence[review.Kind]
		if !ok || rank > bestRank {
			continue
		}
		if best.ID == "" || rank < bestRank || review.ID < best.ID {
			best, bestRank = review, rank
		}
	}
	switch best.Kind {
	case domain.ReviewAccessBlocked, domain.ReviewSourceDrift:
		return domain.GapBlockedSource, best.ID != ""
	case domain.ReviewInvalidDocument:
		return domain.GapInvalidDocument, true
	case domain.ReviewAmbiguousClassification, domain.ReviewRevisionConflict:
		return domain.GapAmbiguous, true
	}
	return "", false
}

// CoverageGapID is not enough to join before the gap exists; linked reviews are
// therefore matched by explicit expectation details when available.
func matchesReviewGap(id string, expectation Expectation, gaps []domain.CoverageGap) bool {
	for _, gap := range gaps {
		if gap.ID == id {
			return gapKey(gap.IssuerID, gap.FiscalPeriodEnd, gap.PeriodKind, gap.Scope, gap.Assurance) == expectationKey(expectation)
		}
	}
	return false
}
func sortedMembers(members []domain.Issuer) []domain.Issuer {
	out := append([]domain.Issuer(nil), members...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func expectationKey(e Expectation) string {
	return gapKey(e.IssuerID, e.FiscalPeriodEnd, e.PeriodKind, e.Scope, e.Assurance)
}
func gapKey(issuer string, end time.Time, period domain.PeriodKind, scope domain.ReportScope, assurance domain.Assurance) string {
	return fmt.Sprintf("%s|%s|%s|%s|%s", issuer, end.UTC().Format("2006-01-02"), period, scope, assurance)
}
