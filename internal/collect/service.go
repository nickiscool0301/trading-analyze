package collect

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/classify"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/validate"
)

var (
	ErrAdapterNotFound = errors.New("source adapter not found")
	ErrInvalidAdapter  = errors.New("source adapter is nil")
)

type Service struct {
	repo       Repository
	adapters   AdapterRegistry
	classifier Classifier
	validator  Validator
	objects    ObjectStore

	mu              sync.Mutex
	verifiedObjects map[string]struct{}
	publications    map[string]struct{}
}

func New(repo Repository, registry AdapterRegistry, classifier Classifier, validator Validator, objects ObjectStore) *Service {
	return &Service{repo: repo, adapters: registry, classifier: classifier, validator: validator, objects: objects,
		verifiedObjects: make(map[string]struct{}), publications: make(map[string]struct{})}
}

func (s *Service) Run(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) (summary domain.RunSummary, runErr error) {
	run, err := s.repo.StartRun(ctx, source, issuer, window)
	if err != nil {
		return summary, err
	}
	defer func() {
		finished := time.Now().UTC()
		run.FinishedAt = &finished
		run.Status = statusFor(summary, runErr)
		finishErr := s.repo.FinishRun(ctx, run, summary, runErr)
		runErr = errors.Join(runErr, finishErr)
	}()

	if s.adapters == nil {
		return summary, ErrAdapterNotFound
	}
	adapter, err := s.adapters.For(source.AdapterKind)
	if err != nil {
		return summary, err
	}
	if adapter == nil {
		return summary, ErrInvalidAdapter
	}
	candidates, err := adapter.Discover(ctx, source, issuer, window)
	if err != nil {
		return summary, err
	}
	for _, candidate := range candidates {
		summary.Discovered++
		candidate.SourceID = source.ID
		candidate.IssuerID = issuer.ID
		if err := s.collectCandidate(ctx, source, issuer, adapter, candidate, &summary); err != nil {
			if handled := s.handleCandidateError(ctx, source, candidate, err, &summary); !handled {
				return summary, err
			}
		}
	}
	return summary, nil
}

func statusFor(summary domain.RunSummary, err error) domain.RunStatus {
	if err != nil {
		return domain.RunFailed
	}
	if summary.ReviewCases > 0 || summary.Rejected > 0 {
		return domain.RunPartial
	}
	return domain.RunSucceeded
}

func (s *Service) collectCandidate(ctx context.Context, source domain.Source, issuer domain.Issuer, adapter adapters.SourceAdapter, candidate domain.Candidate, summary *domain.RunSummary) error {
	storedCandidate, err := s.repo.UpsertCandidate(ctx, candidate)
	if err != nil {
		return err
	}
	result, err := s.classifier.Classify(storedCandidate)
	if err != nil {
		return err
	}
	fetched, err := adapter.Fetch(ctx, storedCandidate)
	if err != nil {
		return err
	}
	summary.Fetched++
	if fetched.Body == nil {
		return errors.New("adapter returned nil response body")
	}
	validated, validateErr := s.validateAndClose(ctx, fetched.Body)
	if validateErr != nil {
		return validateErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	key, err := s.objects.PutVerified(ctx, validated)
	if err != nil {
		return err
	}
	if err := s.persistVerified(ctx, validated, key, summary); err != nil {
		return err
	}
	report, err := s.repo.UpsertFinancialReport(ctx, reportFromResult(issuer, result))
	if err != nil {
		return err
	}
	revisionRecord := revisionFromCandidate(report.ID, storedCandidate, result)
	if supersededReportID, ok := storedCandidate.Metadata["supersedes_financial_report_id"].(string); ok && supersededReportID != "" && supersededReportID != report.ID {
		return domain.ErrCrossReportSupersession
	}
	revision, err := s.repo.CreateRevision(ctx, revisionRecord)
	if err != nil {
		return err
	}
	document, err := s.repo.CreateDocument(ctx, domain.Document{ReportRevisionID: revision.ID, ObjectSHA256: validated.SHA256, Language: result.Language})
	if err != nil {
		return err
	}
	publicationKey := source.ID + "|" + storedCandidate.ArtifactURL + "|" + document.ID
	if s.seenPublication(publicationKey) {
		return nil
	}
	publication := domain.Publication{SourceID: source.ID, DocumentID: document.ID, LandingURL: storedCandidate.LandingURL, ArtifactURL: storedCandidate.ArtifactURL, FinalURL: fetched.FinalURL, PublishedAt: storedCandidate.PublishedAt, RetrievedAt: time.Now().UTC(), OriginalTitle: storedCandidate.OriginalTitle, OriginalCategory: storedCandidate.OriginalCategory, ResponseHeaders: fetched.Headers}
	if err := s.createPublication(ctx, publication, summary); err != nil {
		return err
	}
	s.rememberPublication(publicationKey)
	return nil
}

func (s *Service) validateAndClose(ctx context.Context, body io.ReadCloser) (validate.Result, error) {
	result, err := s.validator.Validate(ctx, body)
	closeErr := body.Close()
	if err != nil {
		if closeErr != nil {
			return validate.Result{}, errors.Join(err, closeErr)
		}
		return result, err
	}
	if closeErr != nil {
		return validate.Result{}, closeErr
	}
	return result, nil
}

func (s *Service) persistVerified(ctx context.Context, result validate.Result, key string, summary *domain.RunSummary) error {
	_, err := s.repo.UpsertStoredObject(ctx, domain.StoredObject{SHA256: result.SHA256, MediaType: result.MediaType, ByteLength: result.ByteLength, ObjectKey: key, ScanStatus: "clean"})
	if err != nil {
		return err
	}
	if s.markObject(result.SHA256) {
		summary.Verified++
		summary.NewObjects++
	} else {
		summary.Deduplicated++
	}
	return nil
}

func (s *Service) createPublication(ctx context.Context, publication domain.Publication, summary *domain.RunSummary) error {
	if _, err := s.repo.CreatePublication(ctx, publication); err != nil {
		return err
	}
	summary.NewPublications++
	return nil
}

func (s *Service) handleCandidateError(ctx context.Context, source domain.Source, candidate domain.Candidate, err error, summary *domain.RunSummary) bool {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var rejected validate.Rejected
	if errors.As(err, &rejected) && rejected.SafeToQuarantine {
		summary.Rejected++
		key, quarantineErr := s.objects.PutQuarantine(ctx, rejected.SHA256, rejected.Bytes)
		if quarantineErr != nil {
			return false
		}
		if _, quarantineErr = s.repo.RecordQuarantineObject(ctx, domain.QuarantineObject{SHA256: rejected.SHA256, ObjectKey: key, ByteLength: rejected.ByteLength, Reason: rejected.Reason}); quarantineErr != nil {
			return false
		}
		summary.Quarantined++
		if errors.Is(err, validate.ErrUnsupportedContent) {
			return s.createReview(ctx, source, candidate, domain.ReviewInvalidDocument, err, summary)
		}
		return true
	}
	kind := domain.ReviewKind("")
	switch {
	case errors.Is(err, classify.ErrAmbiguous):
		kind = domain.ReviewAmbiguousClassification
	case errors.Is(err, fetch.ErrAccessBlocked):
		kind = domain.ReviewAccessBlocked
	case errors.Is(err, fetch.ErrGone):
		kind = domain.ReviewSourceDrift
	case errors.Is(err, validate.ErrUnsupportedContent), errors.Is(err, validate.ErrTooLarge):
		kind = domain.ReviewInvalidDocument
	case errors.Is(err, domain.ErrCrossReportSupersession):
		kind = domain.ReviewRevisionConflict
	default:
		if errors.Is(err, validate.ErrInfected) || errors.Is(err, validate.ErrScan) {
			summary.Rejected++
			return true
		}
		if errors.As(err, &rejected) {
			summary.Rejected++
			if rejected.SafeToQuarantine {
				key, quarantineErr := s.objects.PutQuarantine(ctx, rejected.SHA256, rejected.Bytes)
				if quarantineErr != nil {
					return false
				}
				if _, quarantineErr = s.repo.RecordQuarantineObject(ctx, domain.QuarantineObject{SHA256: rejected.SHA256, ObjectKey: key, ByteLength: rejected.ByteLength, Reason: rejected.Reason}); quarantineErr != nil {
					return false
				}
				summary.Quarantined++
				return s.createReview(ctx, source, candidate, domain.ReviewInvalidDocument, err, summary)
			}
			return false
		}
		return false
	}
	return s.createReview(ctx, source, candidate, kind, err, summary)
}

func (s *Service) createReview(ctx context.Context, source domain.Source, candidate domain.Candidate, kind domain.ReviewKind, err error, summary *domain.RunSummary) bool {
	if _, reviewErr := s.repo.CreateReviewCase(ctx, domain.ReviewCase{Kind: kind, Status: domain.ReviewOpen, SourceID: source.ID, IssuerID: candidate.IssuerID, CandidateID: candidate.ID, Details: map[string]any{"error": err.Error()}}); reviewErr != nil {
		return false
	}
	summary.ReviewCases++
	return true
}

func reportFromResult(issuer domain.Issuer, result classify.Result) domain.FinancialReport {
	return domain.FinancialReport{IssuerID: issuer.ID, FiscalPeriodEnd: fiscalPeriodEnd(issuer, result), PeriodKind: result.PeriodKind, ReportType: domain.ReportFinancialStatement, Scope: result.Scope, Assurance: result.Assurance}
}

func fiscalPeriodEnd(issuer domain.Issuer, result classify.Result) time.Time {
	month, day := issuer.FiscalYearEndMonth, issuer.FiscalYearEndDay
	if month == 0 {
		month, day = time.December, 31
	}
	if day == 0 {
		day = 31
	}
	if result.PeriodKind == domain.PeriodAnnual || result.PeriodKind == domain.PeriodInterim || result.Quarter == 0 {
		return time.Date(result.FiscalYear, month, day, 0, 0, 0, 0, time.UTC)
	}
	endMonth := int(month) - (4-result.Quarter)*3
	endYear := result.FiscalYear
	for endMonth <= 0 {
		endMonth += 12
		endYear--
	}
	end := time.Date(endYear, time.Month(endMonth)+1, 0, 0, 0, 0, 0, time.UTC)
	return end
}

func revisionFromCandidate(reportID string, candidate domain.Candidate, result classify.Result) domain.ReportRevision {
	revision := domain.ReportRevision{FinancialReportID: reportID, RevisionKind: result.RevisionKind, PublishedAt: candidate.PublishedAt}
	if candidate.Metadata != nil {
		if value, ok := candidate.Metadata["supersedes_revision_id"].(string); ok {
			revision.SupersedesRevisionID = value
		}
	}
	return revision
}

func (s *Service) markObject(hash string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, exists := s.verifiedObjects[hash]
	s.verifiedObjects[hash] = struct{}{}
	return !exists
}
func (s *Service) seenPublication(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, exists := s.publications[key]
	return exists
}
func (s *Service) rememberPublication(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publications[key] = struct{}{}
}
