package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/collect"
	"trading-analyze/internal/coverage"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/store/object"
)

var ErrNonCanonicalSnapshot = collect.ErrNonCanonicalSnapshot

type RunOptions = collect.RunOptions

type Clock interface{ Now() time.Time }
type Collector interface {
	RunForSnapshot(context.Context, domain.UniverseSnapshot, domain.Source, domain.Issuer, adapters.DateWindow, collect.RunOptions) (domain.RunSummary, error)
}
type CoverageRunner interface {
	Reconcile(context.Context, string, time.Time, int) (coverage.Summary, error)
}
type VerifiedObjectLister interface {
	ListVerified(context.Context, int) ([]object.VerifiedObject, error)
}
type SafeOrphanReconciler interface {
	ReconcileOrphansWithObjects(context.Context, []object.VerifiedObject) (OrphanSummary, error)
}
type SourceFreshnessRepository interface {
	SourceFreshness(context.Context, time.Time) ([]SourceFreshness, error)
}

type OperationsRepository interface {
	ActiveSnapshot(context.Context, time.Time) (domain.UniverseSnapshot, error)
	Snapshot(context.Context, string) (domain.UniverseSnapshot, error)
	DueSources(context.Context, time.Time) ([]domain.Source, error)
	AllSources(context.Context, time.Time) ([]domain.Source, error)
	IssuerAt(context.Context, string, time.Time) (domain.Issuer, error)
	IssuerByID(context.Context, string) (domain.Issuer, error)
	SourceIssuer(context.Context, domain.Source, time.Time) (domain.Issuer, error)
	LastSuccessfulRun(context.Context, string, string) (time.Time, error)
	Run(context.Context, string) (domain.CollectionRun, error)
	ReviewList(context.Context, ReviewFilter) ([]domain.ReviewCase, error)
	Resolve(context.Context, string, map[string]any, time.Time) error
	Status(context.Context) (Status, error)
	ReconcileOrphans(context.Context) (OrphanSummary, error)
	BackfillCursor(context.Context, string, string) (time.Time, error)
	SaveBackfillCursor(context.Context, string, string, time.Time) error
}

type OrphanSummary struct {
	MissingObjects   int `json:"missing_objects"`
	UnadoptedObjects int `json:"unadopted_objects"`
	Reviews          int `json:"reviews"`
}
type OperationsDependencies struct {
	Repository OperationsRepository
	Collector  Collector
	Coverage   CoverageRunner
	Objects    VerifiedObjectLister
	Clock      Clock
	Years      int
	Logger     *slog.Logger
}

type OperationsService struct {
	repo      OperationsRepository
	collector Collector
	coverage  CoverageRunner
	objects   VerifiedObjectLister
	clock     Clock
	years     int
	logger    *slog.Logger
}

func NewOperations(deps OperationsDependencies) *OperationsService {
	clock := deps.Clock
	if clock == nil {
		clock = wallClock{}
	}
	years := deps.Years
	if years <= 0 {
		years = 5
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &OperationsService{repo: deps.Repository, collector: deps.Collector, coverage: deps.Coverage, objects: deps.Objects, clock: clock, years: years, logger: logger}
}

func (s *OperationsService) Incremental(ctx context.Context, allow bool) error {
	s.logger.Info("incremental collection requested", "allow_noncanonical", allow)
	return s.incremental(ctx, allow, "")
}

func (s *OperationsService) IncrementalExchange(ctx context.Context, allow bool) error {
	s.logger.Info("exchange incremental collection requested", "allow_noncanonical", allow)
	return s.incremental(ctx, allow, domain.SourceExchange)
}

func (s *OperationsService) IncrementalIssuerIR(ctx context.Context, allow bool) error {
	return s.incremental(ctx, allow, domain.SourceIssuerIR)
}

func (s *OperationsService) incremental(ctx context.Context, allow bool, onlyOwner domain.SourceKind) error {
	now := s.clock.Now()
	snapshot, err := s.repo.ActiveSnapshot(ctx, now)
	if err != nil {
		return err
	}
	if err := collect.RequireCanonical(snapshot, allow); err != nil {
		return err
	}
	sources, err := s.repo.DueSources(ctx, now)
	if err != nil {
		return err
	}
	var collectionErrors []error
	for _, source := range sources {
		if !source.Enabled {
			continue
		}
		if onlyOwner != "" && source.OwnerKind != onlyOwner {
			continue
		}
		if source.OwnerKind == domain.SourceExchange {
			for _, issuer := range snapshot.Members {
				last, lastErr := s.repo.LastSuccessfulRun(ctx, source.ID, issuer.ID)
				if lastErr != nil {
					collectionErrors = append(collectionErrors, fmt.Errorf("load last run for source %s issuer %s: %w", source.ID, issuer.Ticker, lastErr))
					continue
				}
				if !last.IsZero() && now.Before(last.Add(24*time.Hour)) {
					continue
				}
				if err := s.run(ctx, snapshot, source, issuer, adapters.DateWindow{From: now.AddDate(0, 0, -1), To: now}, allow); err != nil {
					collectionErrors = append(collectionErrors, fmt.Errorf("incremental source %s issuer %s: %w", source.ID, issuer.Ticker, err))
				}
			}
			continue
		}
		issuer, err := s.repo.SourceIssuer(ctx, source, now)
		if err != nil {
			collectionErrors = append(collectionErrors, fmt.Errorf("resolve source %s: %w", source.ID, err))
			continue
		}
		if !snapshotHasIssuer(snapshot, issuer.ID) {
			s.logger.Info("skipping source outside canonical snapshot", "source_id", source.ID, "ticker", issuer.Ticker)
			continue
		}
		last, lastErr := s.repo.LastSuccessfulRun(ctx, source.ID, issuer.ID)
		if lastErr != nil {
			collectionErrors = append(collectionErrors, fmt.Errorf("load last run for source %s issuer %s: %w", source.ID, issuer.Ticker, lastErr))
			continue
		}
		if !last.IsZero() && now.Before(last.Add(7*24*time.Hour)) {
			continue
		}
		if err := s.run(ctx, snapshot, source, issuer, adapters.DateWindow{From: now.AddDate(0, 0, -7), To: now}, allow); err != nil {
			collectionErrors = append(collectionErrors, fmt.Errorf("incremental source %s issuer %s: %w", source.ID, issuer.Ticker, err))
		}
	}
	return errors.Join(collectionErrors...)
}

func (s *OperationsService) Backfill(ctx context.Context, years int, allow bool) error {
	s.logger.Info("backfill collection requested", "years", years, "allow_noncanonical", allow)
	now := s.clock.Now()
	snapshot, err := s.repo.ActiveSnapshot(ctx, now)
	if err != nil {
		return err
	}
	if err := collect.RequireCanonical(snapshot, allow); err != nil {
		return err
	}
	sources, err := s.repo.AllSources(ctx, now)
	if err != nil {
		return err
	}
	windows := collect.BackfillWindows(now, years)
	var collectionErrors []error
	for _, source := range sources {
		issuers := snapshot.Members
		if source.OwnerKind != domain.SourceExchange {
			issuer, sourceErr := s.repo.SourceIssuer(ctx, source, now)
			if sourceErr != nil {
				collectionErrors = append(collectionErrors, fmt.Errorf("resolve source %s: %w", source.ID, sourceErr))
				continue
			}
			if !snapshotHasIssuer(snapshot, issuer.ID) {
				s.logger.Info("skipping source outside canonical snapshot", "source_id", source.ID, "ticker", issuer.Ticker)
				continue
			}
			issuers = []domain.Issuer{issuer}
		}
		for _, issuer := range issuers {
			cursor, cursorErr := s.repo.BackfillCursor(ctx, source.ID, issuer.ID)
			if cursorErr != nil {
				collectionErrors = append(collectionErrors, fmt.Errorf("load backfill cursor for source %s issuer %s: %w", source.ID, issuer.Ticker, cursorErr))
				continue
			}
			for index, window := range windows {
				if !cursor.IsZero() && window.From.After(cursor) {
					continue
				}
				if err := s.run(ctx, snapshot, source, issuer, adapters.DateWindow(window), allow); err != nil {
					collectionErrors = append(collectionErrors, fmt.Errorf("collect source %s issuer %s window %s..%s: %w", source.ID, issuer.Ticker, window.From.Format("2006-01-02"), window.To.Format("2006-01-02"), err))
					break
				}
				next := time.Time{}
				if index+1 < len(windows) {
					next = windows[index+1].From
				}
				if err := s.repo.SaveBackfillCursor(ctx, source.ID, issuer.ID, next); err != nil {
					collectionErrors = append(collectionErrors, fmt.Errorf("save backfill cursor for source %s issuer %s: %w", source.ID, issuer.Ticker, err))
					break
				}
			}
		}
	}
	return errors.Join(collectionErrors...)
}

func (s *OperationsService) CollectIssuer(ctx context.Context, ticker string, from time.Time, allow bool) error {
	now := s.clock.Now()
	// Explicit collection targets the current universe while the requested date
	// controls the archive window. Historical snapshots may not exist yet.
	snapshot, err := s.repo.ActiveSnapshot(ctx, now)
	if err != nil {
		return err
	}
	if err := collect.RequireCanonical(snapshot, allow); err != nil {
		return err
	}
	issuer, err := s.repo.IssuerAt(ctx, strings.ToUpper(strings.TrimSpace(ticker)), now)
	if err != nil {
		return err
	}
	if err := collect.ValidateIssuerSelection(issuer.Ticker, snapshot.Members); err != nil {
		return err
	}
	sources, err := s.repo.AllSources(ctx, now)
	if err != nil {
		return err
	}
	collected := false
	for _, source := range sources {
		if strings.EqualFold(source.Ticker, issuer.Ticker) || source.IssuerID == issuer.ID {
			resolved, resolveErr := s.repo.SourceIssuer(ctx, source, now)
			if resolveErr != nil {
				return fmt.Errorf("resolve source %s for issuer %s: %w", source.ID, issuer.Ticker, resolveErr)
			}
			if resolved.ID != issuer.ID {
				continue
			}
			if err := s.run(ctx, snapshot, source, issuer, adapters.DateWindow{From: from, To: now}, allow); err != nil {
				return err
			}
			collected = true
		}
	}
	if collected {
		return nil
	}
	return fmt.Errorf("source for issuer %q not found", issuer.Ticker)
}

func (s *OperationsService) Retry(ctx context.Context, id string) error {
	s.logger.Info("collection retry requested", "run_id", id)
	run, err := s.repo.Run(ctx, id)
	if err != nil {
		return err
	}
	if err := ValidateRetry(run); err != nil {
		return err
	}
	now := s.clock.Now()
	snapshot, err := s.repo.Snapshot(ctx, run.UniverseSnapshotID)
	if run.UniverseSnapshotID == "" {
		snapshot, err = s.repo.ActiveSnapshot(ctx, now)
	}
	if err != nil {
		return err
	}
	sources, err := s.repo.AllSources(ctx, now)
	if err != nil {
		return err
	}
	for _, source := range sources {
		if source.ID != run.SourceID {
			continue
		}
		issuer, issuerErr := s.repo.IssuerByID(ctx, run.IssuerID)
		if issuerErr != nil {
			return issuerErr
		}
		_, err = s.collector.RunForSnapshot(ctx, snapshot, source, issuer, adapters.DateWindow{From: run.WindowStart, To: run.WindowEnd}, collect.RunOptions{AllowNoncanonical: run.Summary.AllowNoncanonical})
		return err
	}
	return errors.New("source for collection run not found")
}

func (s *OperationsService) Status(ctx context.Context) (Status, error) {
	status, err := s.repo.Status(ctx)
	if err != nil {
		return status, err
	}
	if detailed, ok := s.repo.(SourceFreshnessRepository); ok {
		status.SourceFreshness, err = detailed.SourceFreshness(ctx, s.clock.Now())
	}
	return status, err
}
func (s *OperationsService) ListReviews(ctx context.Context, filter ReviewFilter) ([]domain.ReviewCase, error) {
	return s.repo.ReviewList(ctx, filter)
}
func (s *OperationsService) ResolveReview(ctx context.Context, id string, resolution map[string]any) error {
	return s.repo.Resolve(ctx, id, resolution, s.clock.Now())
}
func (s *OperationsService) Reconcile(ctx context.Context) error {
	s.logger.Info("reconciliation requested")
	now := s.clock.Now()
	snapshot, err := s.repo.ActiveSnapshot(ctx, now)
	if err != nil {
		return err
	}
	if err := collect.RequireCanonical(snapshot, false); err != nil {
		return err
	}
	if s.coverage == nil {
		return ErrNotConfigured
	}
	if _, err := s.coverage.Reconcile(ctx, snapshot.ID, now, s.years); err != nil {
		return err
	}
	if s.objects != nil {
		objects, err := s.objects.ListVerified(ctx, 0)
		if err != nil {
			return err
		}
		if safe, ok := s.repo.(SafeOrphanReconciler); ok {
			_, err = safe.ReconcileOrphansWithObjects(ctx, objects)
			return err
		}
	}
	_, err = s.repo.ReconcileOrphans(ctx)
	return err
}
func (s *OperationsService) run(ctx context.Context, snapshot domain.UniverseSnapshot, source domain.Source, issuer domain.Issuer, window adapters.DateWindow, allow bool) error {
	if s.collector == nil {
		return ErrNotConfigured
	}
	_, err := s.collector.RunForSnapshot(ctx, snapshot, source, issuer, window, collect.RunOptions{AllowNoncanonical: allow})
	return err
}

func snapshotHasIssuer(snapshot domain.UniverseSnapshot, issuerID string) bool {
	for _, member := range snapshot.Members {
		if member.ID == issuerID {
			return true
		}
	}
	return false
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now().UTC() }
