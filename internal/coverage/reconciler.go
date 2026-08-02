package coverage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"time"

	"trading-analyze/internal/domain"
)

var (
	ErrSnapshotNotCanonical = errors.New("universe snapshot is not active canonical snapshot")
	ErrSnapshotMembership   = errors.New("issuer is not a member of snapshot as of reconciliation time")
)

type ReportEvidence struct {
	Report    domain.FinancialReport
	Revision  domain.ReportRevision
	Documents []DocumentEvidence
	// These fields keep the in-memory port source-compatible with the first Task12 fixtures.
	Document        domain.Document
	Object          domain.StoredObject
	Publications    []domain.Publication
	SourceOwnerKind domain.SourceKind
	SourceIssuerID  string
}

type DocumentEvidence struct {
	Document     domain.Document
	Object       domain.StoredObject
	Publications []PublicationEvidence
}

type PublicationEvidence struct {
	Publication  domain.Publication
	SourceKind   domain.SourceKind
	SourceIssuer string
}

type SnapshotData struct {
	Snapshot   domain.UniverseSnapshot
	Evidence   []ReportEvidence
	Candidates []domain.Candidate
	Reviews    []domain.ReviewCase
	Gaps       []domain.CoverageGap
}

type Transition struct {
	Expectation Expectation
	Status      domain.GapStatus
	Reason      domain.GapReason
}

type Repository interface {
	ReconcileCoverage(ctx context.Context, snapshotID string, asOf time.Time, plan func(SnapshotData) (Summary, []Transition, error)) (Summary, error)
}

type Summary struct {
	Expectations int
	Verified     int
	Open         int
	Resolved     int
	GapsByReason map[domain.GapReason]int
}

type Reconciler struct {
	repo   Repository
	logger *slog.Logger
}

func New(repo Repository, loggers ...*slog.Logger) *Reconciler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if len(loggers) > 0 && loggers[0] != nil {
		logger = loggers[0]
	}
	return &Reconciler{repo: repo, logger: logger}
}

func (r *Reconciler) Reconcile(ctx context.Context, snapshotID string, asOf time.Time, completedYears int) (Summary, error) {
	r.logger.Info("coverage reconciliation started", "snapshot_id", snapshotID)
	if err := ctx.Err(); err != nil {
		return Summary{}, err
	}
	asOf = NormalizeAsOf(asOf)
	return r.repo.ReconcileCoverage(ctx, snapshotID, asOf, func(data SnapshotData) (Summary, []Transition, error) {
		return reconcileSnapshot(ctx, data, asOf, completedYears)
	})
}

func reconcileSnapshot(ctx context.Context, data SnapshotData, asOf time.Time, completedYears int) (Summary, []Transition, error) {
	if !data.Snapshot.Canonical {
		return Summary{}, nil, ErrSnapshotNotCanonical
	}
	transitions := make([]Transition, 0)
	summary := Summary{GapsByReason: make(map[domain.GapReason]int)}
	for _, issuer := range sortedMembers(data.Snapshot.Members) {
		items, err := BuildExpectations(issuer, asOf, completedYears)
		if err != nil {
			return Summary{}, nil, err
		}
		summary.Expectations += len(items)
		for _, expectation := range items {
			if err := ctx.Err(); err != nil {
				return Summary{}, nil, err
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
	return summary, transitions, nil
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
	selected, ok := latestActiveRevision(candidates)
	if ok && evidenceVerified(selected, expectation.RequiredLanguage) {
		return Transition{Expectation: expectation, Status: domain.GapResolved}, true
	}
	if reason, ok := reviewReason(expectation, data.Reviews, data.Gaps, data.Candidates); ok {
		return Transition{Expectation: expectation, Status: domain.GapOpen, Reason: reason}, false
	}
	if !ok {
		return Transition{Expectation: expectation, Status: domain.GapOpen, Reason: domain.GapMissingReport}, false
	}
	return Transition{Expectation: expectation, Status: domain.GapOpen, Reason: domain.GapMissingVietnameseDocument}, false
}

func latestActiveRevision(candidates []ReportEvidence) (ReportEvidence, bool) {
	if len(candidates) == 0 {
		return ReportEvidence{}, false
	}
	superseded := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		if candidate.Revision.SupersedesRevisionID != "" {
			superseded[candidate.Revision.SupersedesRevisionID] = struct{}{}
		}
	}
	active := make([]ReportEvidence, 0, len(candidates))
	for _, candidate := range candidates {
		if _, ok := superseded[candidate.Revision.ID]; !ok {
			active = append(active, candidate)
		}
	}
	if len(active) == 0 {
		return ReportEvidence{}, false
	}
	sort.SliceStable(active, func(i, j int) bool {
		left, right := active[i].Revision.PublishedAt, active[j].Revision.PublishedAt
		if left == nil && right == nil {
			return active[i].Revision.ID > active[j].Revision.ID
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
		return active[i].Revision.ID > active[j].Revision.ID
	})
	return active[0], true
}

func evidenceVerified(candidate ReportEvidence, required domain.Language) bool {
	if required != domain.LanguageVietnamese && required != domain.LanguageBilingual {
		return false
	}
	documents := candidate.Documents
	if len(documents) == 0 && candidate.Document.ID != "" {
		documents = []DocumentEvidence{{Document: candidate.Document, Object: candidate.Object, Publications: legacyPublications(candidate)}}
	}
	for _, document := range documents {
		if document.Object.ScanStatus != "clean" || document.Document.ObjectSHA256 == "" || document.Document.ObjectSHA256 != document.Object.SHA256 || (document.Document.Language != domain.LanguageVietnamese && document.Document.Language != domain.LanguageBilingual) || document.Document.ReportRevisionID != candidate.Revision.ID || candidate.Revision.FinancialReportID != candidate.Report.ID {
			continue
		}
		for _, publication := range document.Publications {
			if validFirstPartyPublication(publication, candidate.Report.IssuerID) {
				return true
			}
		}
	}
	return false
}

func legacyPublications(candidate ReportEvidence) []PublicationEvidence {
	result := make([]PublicationEvidence, 0, len(candidate.Publications))
	for _, publication := range candidate.Publications {
		result = append(result, PublicationEvidence{Publication: publication, SourceKind: candidate.SourceOwnerKind, SourceIssuer: candidate.SourceIssuerID})
	}
	return result
}

func validFirstPartyPublication(publication PublicationEvidence, issuerID string) bool {
	switch publication.SourceKind {
	case domain.SourceIssuerIR:
		return publication.SourceIssuer == issuerID
	case domain.SourceExchange, domain.SourceRegulator, domain.SourceDepository:
		return true
	default:
		return false
	}
}

func reviewReason(expectation Expectation, reviews []domain.ReviewCase, gaps []domain.CoverageGap, candidates []domain.Candidate) (domain.GapReason, bool) {
	precedence := map[domain.ReviewKind]int{domain.ReviewAccessBlocked: 1, domain.ReviewSourceDrift: 1, domain.ReviewInvalidDocument: 2, domain.ReviewAmbiguousClassification: 3, domain.ReviewRevisionConflict: 4, domain.ReviewCoverageGap: 5}
	best := domain.ReviewCase{}
	bestRank := 999
	for _, review := range reviews {
		if review.Status != domain.ReviewOpen || (review.IssuerID != "" && review.IssuerID != expectation.IssuerID) {
			continue
		}
		if !reviewMatchesExpectation(review, expectation, gaps, candidates) {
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

func reviewMatchesExpectation(review domain.ReviewCase, expectation Expectation, gaps []domain.CoverageGap, candidates []domain.Candidate) bool {
	if review.CoverageGapID != "" {
		return matchesReviewGap(review.CoverageGapID, expectation, gaps)
	}
	if review.CandidateID != "" {
		found := false
		for _, candidate := range candidates {
			if candidate.ID == review.CandidateID {
				if candidate.IssuerID != expectation.IssuerID {
					return false
				}
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return exactExpectationDetails(review.Details, expectation)
}

func exactExpectationDetails(details map[string]any, expectation Expectation) bool {
	if details == nil {
		return false
	}
	if nested, ok := details["expectation"]; ok {
		nestedMap, valid := nested.(map[string]any)
		if !valid {
			return false
		}
		details = nestedMap
	}
	issuer, issuerOK := details["issuer_id"].(string)
	periodEnd, endOK := details["fiscal_period_end"].(string)
	period, periodOK := details["period_kind"].(string)
	scope, scopeOK := details["scope"].(string)
	assurance, assuranceOK := details["assurance"].(string)
	if !issuerOK || !endOK || !periodOK || !scopeOK || !assuranceOK {
		return false
	}
	parsedEnd, err := time.Parse("2006-01-02", periodEnd)
	return err == nil && issuer == expectation.IssuerID && parsedEnd.Equal(expectation.FiscalPeriodEnd) && domain.PeriodKind(period) == expectation.PeriodKind && domain.ReportScope(scope) == expectation.Scope && domain.Assurance(assurance) == expectation.Assurance
}

// A CoverageGapID is accepted only after resolving it to the exact expectation.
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
