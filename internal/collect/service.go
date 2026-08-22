package collect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/classify"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/logging"
	"trading-analyze/internal/validate"
)

var (
	ErrAdapterNotFound = adapters.ErrUnknownAdapter
	ErrInvalidAdapter  = errors.New("source adapter is nil")
)

type Service struct {
	repo       Repository
	adapters   AdapterRegistry
	classifier Classifier
	validator  Validator
	objects    ObjectStore
	logger     *slog.Logger
}

func New(repo Repository, registry AdapterRegistry, classifier Classifier, validator Validator, objects ObjectStore, loggers ...*slog.Logger) *Service {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if len(loggers) > 0 && loggers[0] != nil {
		logger = loggers[0]
	}
	return &Service{repo: repo, adapters: registry, classifier: classifier, validator: validator, objects: objects, logger: logger}
}

func (s *Service) Run(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) (summary domain.RunSummary, runErr error) {
	return s.RunWithOptions(ctx, source, issuer, window, RunOptions{})
}

type RunOptions struct{ AllowNoncanonical bool }

func (s *Service) RunForSnapshot(ctx context.Context, snapshot domain.UniverseSnapshot, source domain.Source, issuer domain.Issuer, window adapters.DateWindow, options RunOptions) (domain.RunSummary, error) {
	if err := RequireCanonical(snapshot, options.AllowNoncanonical); err != nil {
		return domain.RunSummary{}, err
	}
	if err := ValidateIssuerSelection(issuer.Ticker, snapshot.Members); err != nil {
		return domain.RunSummary{}, err
	}
	return s.RunWithSnapshot(ctx, snapshot, source, issuer, window, options)
}

// RunWithOptions records explicit development overrides in the durable run summary.
func (s *Service) RunWithOptions(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow, options RunOptions) (summary domain.RunSummary, runErr error) {
	return s.runWithSnapshot(ctx, domain.UniverseSnapshot{}, source, issuer, window, options)
}

func (s *Service) RunWithSnapshot(ctx context.Context, snapshot domain.UniverseSnapshot, source domain.Source, issuer domain.Issuer, window adapters.DateWindow, options RunOptions) (summary domain.RunSummary, runErr error) {
	return s.runWithSnapshot(ctx, snapshot, source, issuer, window, options)
}

func (s *Service) runWithSnapshot(ctx context.Context, snapshot domain.UniverseSnapshot, source domain.Source, issuer domain.Issuer, window adapters.DateWindow, options RunOptions) (summary domain.RunSummary, runErr error) {
	s.logger.Info("collection started", "source_id", source.ID, "issuer_id", issuer.ID)
	summary.AllowNoncanonical = options.AllowNoncanonical
	run, err := s.repo.StartRun(ctx, snapshot, source, issuer, window)
	if err != nil {
		return summary, err
	}
	s.logger.Info("collection run started", "run_id", run.ID, "source_id", source.ID, "issuer_id", issuer.ID)
	defer func() {
		finishCtx, cancelFinish := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancelFinish()
		if recovered := recover(); recovered != nil {
			panicErr := fmt.Errorf("collection panic: %v", recovered)
			finished := time.Now().UTC()
			run.FinishedAt = &finished
			run.Status = domain.RunFailed
			finishErr := finishRun(s.repo, finishCtx, run, summary, panicErr)
			runErr = errors.Join(panicErr, finishErr)
			panic(recovered)
		}
		finished := time.Now().UTC()
		run.FinishedAt = &finished
		run.Status = statusFor(summary, runErr)
		finishErr := finishRun(s.repo, finishCtx, run, summary, runErr)
		s.logger.Info("collection run finished", "run_id", run.ID, "source_id", source.ID, "issuer_id", issuer.ID, "status", run.Status)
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
	ctx = logging.WithIDs(ctx, logging.IDs{RunID: run.ID, SourceID: source.ID, IssuerID: issuer.ID})
	candidates, err := adapter.Discover(ctx, source, issuer, window)
	if err != nil {
		if errors.Is(err, adapters.ErrAccessBlocked) {
			if !s.createReview(ctx, source, domain.Candidate{SourceID: source.ID, IssuerID: issuer.ID}, domain.ReviewAccessBlocked, err, &summary) {
				return summary, err
			}
			return summary, nil
		}
		var drift *adapters.ErrSourceDrift
		if errors.As(err, &drift) {
			if !s.createReview(ctx, source, domain.Candidate{SourceID: source.ID}, domain.ReviewSourceDrift, err, &summary) {
				return summary, err
			}
			return summary, nil
		}
		return summary, err
	}
	// An empty discovery result is valid for an incremental window, but it must
	// remain explicit in durable run metadata rather than looking like a scan.
	summary.NoCandidates = len(candidates) == 0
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

func finishRun(repo Repository, ctx context.Context, run domain.CollectionRun, summary domain.RunSummary, runErr error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("finish run panic: %v", recovered)
		}
	}()
	return repo.FinishRun(ctx, run, summary, runErr)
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
	fetched, err := adapter.Fetch(ctx, source, storedCandidate)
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
	record := domain.CandidateRecord{
		Report:      reportFromResult(issuer, result),
		Revision:    revisionFromCandidate("", storedCandidate, result),
		Object:      domain.StoredObject{SHA256: validated.SHA256, MediaType: validated.MediaType, ByteLength: validated.ByteLength, ObjectKey: key, ScanStatus: "clean"},
		Document:    domain.Document{ObjectSHA256: validated.SHA256, Language: result.Language},
		Publication: domain.Publication{SourceID: source.ID, LandingURL: storedCandidate.LandingURL, ArtifactURL: storedCandidate.ArtifactURL, FinalURL: fetched.FinalURL, PublishedAt: storedCandidate.PublishedAt, RetrievedAt: time.Now().UTC(), OriginalTitle: storedCandidate.OriginalTitle, OriginalCategory: storedCandidate.OriginalCategory, ResponseHeaders: fetched.Headers},
	}
	persisted, err := s.repo.PersistCandidate(ctx, record)
	if err != nil {
		return err
	}
	if persisted.ObjectCreated {
		summary.Verified++
		summary.NewObjects++
	} else {
		summary.Deduplicated++
	}
	if persisted.PublicationCreated {
		summary.NewPublications++
	}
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

func (s *Service) handleCandidateError(ctx context.Context, source domain.Source, candidate domain.Candidate, err error, summary *domain.RunSummary) bool {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var rejected validate.Rejected
	if errors.As(err, &rejected) && rejected.SafeToQuarantine {
		summary.Rejected++
		key, quarantineErr := s.objects.PutQuarantine(ctx, rejected)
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
	case errors.Is(err, domain.ErrMissingSupersededRevision):
		kind = domain.ReviewRevisionConflict
	default:
		if errors.Is(err, validate.ErrInfected) || errors.Is(err, validate.ErrScan) {
			summary.Rejected++
			return true
		}
		if errors.As(err, &rejected) {
			summary.Rejected++
			if rejected.SafeToQuarantine {
				key, quarantineErr := s.objects.PutQuarantine(ctx, rejected)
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
