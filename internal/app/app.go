package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"trading-analyze/internal/adapters/composition"
	"trading-analyze/internal/adapters/hose"
	"trading-analyze/internal/adapters/ir"
	"trading-analyze/internal/classify"
	"trading-analyze/internal/collect"
	"trading-analyze/internal/config"
	"trading-analyze/internal/coverage"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/schedule"
	"trading-analyze/internal/store/object"
	"trading-analyze/internal/store/postgres"
	"trading-analyze/internal/universe"
	"trading-analyze/internal/validate"
)

var ErrNotConfigured = errors.New("application operation is not configured")

type Operations interface {
	Incremental(context.Context, bool) error
	IncrementalIssuerIR(context.Context, bool) error
	Backfill(context.Context, int, bool) error
	CollectIssuer(context.Context, string, time.Time, bool) error
	Status(context.Context) (Status, error)
	ListReviews(context.Context, ReviewFilter) ([]domain.ReviewCase, error)
	ResolveReview(context.Context, string, map[string]any) error
	Retry(context.Context, string) error
	Reconcile(context.Context) error
}

type Status struct {
	Sources         int               `json:"sources"`
	Runs            int               `json:"runs"`
	Documents       int               `json:"documents"`
	CoverageGaps    int               `json:"coverage_gaps"`
	ReviewCases     int               `json:"review_cases"`
	SourceFreshness []SourceFreshness `json:"source_freshness"`
}

type SourceFreshness struct {
	ID                       string            `json:"id"`
	Name                     string            `json:"name"`
	Kind                     domain.SourceKind `json:"kind"`
	Cadence                  string            `json:"cadence"`
	Enabled                  bool              `json:"enabled"`
	LastSuccessfulFinishedAt *time.Time        `json:"last_successful_finished_at,omitempty"`
	LastAttemptedStartedAt   *time.Time        `json:"last_attempted_started_at,omitempty"`
	LastAttemptedStatus      domain.RunStatus  `json:"last_attempted_status,omitempty"`
	Due                      bool              `json:"due"`
	Stale                    bool              `json:"stale"`
}

type ReviewFilter struct {
	Status   domain.ReviewStatus
	Kind     domain.ReviewKind
	SourceID string
	Ticker   string
}

type App struct {
	Universe   *universe.Service
	Collector  *collect.Service
	Coverage   *coverage.Reconciler
	Repository collect.Repository
	Operations Operations
	Scheduler  *schedule.Scheduler
	Logger     *slog.Logger
}

type Services struct {
	Universe       *universe.Service
	Collector      *collect.Service
	Coverage       *coverage.Reconciler
	Repository     collect.Repository
	OperationsRepo OperationsRepository
	Objects        VerifiedObjectLister
	Logger         *slog.Logger
}

func Assemble(services Services) (*App, func() error, error) {
	if services.OperationsRepo == nil || services.Collector == nil || services.Coverage == nil {
		return nil, nil, errors.New("application services are incomplete")
	}
	logger := services.Logger
	if logger == nil {
		logger = slog.Default()
	}
	operations := NewOperations(OperationsDependencies{Repository: services.OperationsRepo, Collector: services.Collector, Coverage: services.Coverage, Objects: services.Objects, Logger: logger})
	scheduler, err := schedule.New(logger, SchedulerJobs(operations))
	if err != nil {
		return nil, nil, err
	}
	app := &App{Universe: services.Universe, Collector: services.Collector, Coverage: services.Coverage, Repository: services.Repository, Operations: operations, Scheduler: scheduler, Logger: logger}
	return app, func() error { return scheduler.Close() }, nil
}

type cleanup struct {
	once sync.Once
	fn   func() error
	err  error
}

func (c *cleanup) Close() error {
	c.once.Do(func() { c.err = c.fn() })
	return c.err
}

// Build is the sole production composition root. Callers own only the returned cleanup.
func Build(ctx context.Context, cfg config.Config) (*App, func() error, error) {
	pool, err := postgres.Open(ctx, cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("open PostgreSQL: %w", err)
	}
	closeAll := func() error { pool.Close(); return nil }
	if err := postgres.Migrate(ctx, pool); err != nil {
		_ = closeAll()
		return nil, nil, fmt.Errorf("migrate PostgreSQL: %w", err)
	}
	objects, err := object.New(ctx, cfg)
	if err != nil {
		_ = closeAll()
		return nil, nil, fmt.Errorf("open object store: %w", err)
	}
	logger := NewLogger(os.Stderr)
	fetcher := fetch.New(cfg, fetch.WithLogger(logger))
	validator := validate.New(cfg.MaxDocumentBytes, validate.NewClamAV(cfg.ClamAVAddress, 30*time.Second))
	registry, err := composition.NewRegistry(composition.Dependencies{
		Fetcher:           fetcher,
		Renderer:          ir.ChromedpRenderer{Timeout: 30 * time.Second},
		DisclosureBrowser: hose.ChromedpBrowser{Timeout: 30 * time.Second, MaxPages: 100},
		Logger:            logger,
	})
	if err != nil {
		_ = closeAll()
		return nil, nil, fmt.Errorf("compose adapters: %w", err)
	}
	repo := postgres.New(pool)
	collector := collect.New(repo, registry, classify.New(), validator, objects, logger)
	app := &App{
		Universe:   universe.New(fetcher, validator, objects, repo),
		Collector:  collector,
		Coverage:   coverage.New(repo, logger),
		Repository: repo,
		Logger:     logger,
	}
	operations := NewOperations(OperationsDependencies{Repository: postgresOperationsRepository{repo: repo}, Collector: collector, Coverage: app.Coverage, Objects: objects, Logger: logger})
	app.Operations = operations
	scheduler, err := schedule.New(logger, SchedulerJobs(operations))
	if err != nil {
		_ = closeAll()
		return nil, nil, fmt.Errorf("configure scheduler: %w", err)
	}
	app.Scheduler = scheduler
	return app, (&cleanup{fn: func() error {
		var errs []error
		if app.Scheduler != nil {
			errs = append(errs, app.Scheduler.Close())
		}
		errs = append(errs, closeAll())
		return errors.Join(errs...)
	}}).Close, nil
}

func SchedulerJobs(operations Operations) schedule.Jobs {
	return schedule.Jobs{
		DailyHOSE:       func(ctx context.Context) error { return operations.Incremental(ctx, false) },
		WeeklyIssuerIR:  func(ctx context.Context) error { return operations.IncrementalIssuerIR(ctx, false) },
		WeeklyReconcile: func(ctx context.Context) error { return operations.Reconcile(ctx) },
	}
}

func NewLogger(w io.Writer) *slog.Logger {
	return slog.New(&redactingHandler{next: slog.NewJSONHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})})
}

type redactingHandler struct{ next slog.Handler }

func (h *redactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}
func (h *redactingHandler) WithGroup(name string) slog.Handler {
	return &redactingHandler{next: h.next.WithGroup(name)}
}
func (h *redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	filtered := make([]slog.Attr, 0, len(attrs))
	for _, attr := range attrs {
		filtered = append(filtered, redactAttr(attr))
	}
	return &redactingHandler{next: h.next.WithAttrs(filtered)}
}
func (h *redactingHandler) Handle(ctx context.Context, record slog.Record) error {
	copy := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	record.Attrs(func(attr slog.Attr) bool { copy.AddAttrs(redactAttr(attr)); return true })
	return h.next.Handle(ctx, copy)
}
func redactAttr(attr slog.Attr) slog.Attr {
	key := attr.Key
	lowerKey := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", "_"), " ", "_"))
	if _, isBytes := attr.Value.Any().([]byte); isBytes || strings.Contains(lowerKey, "password") || strings.Contains(lowerKey, "secret") || strings.Contains(lowerKey, "token") || strings.Contains(lowerKey, "credential") || strings.Contains(lowerKey, "authorization") || strings.Contains(lowerKey, "access") || strings.Contains(lowerKey, "bytes") || strings.Contains(lowerKey, "body") {
		return slog.String(key, "[REDACTED]")
	}
	if attr.Value.Kind() == slog.KindString {
		return slog.String(key, redactString(attr.Value.String()))
	}
	return attr
}
func redactString(value string) string {
	if parsed, err := url.Parse(value); err == nil && parsed.IsAbs() {
		parsed.User = nil
		if parsed.RawQuery != "" {
			parsed.RawQuery = "[REDACTED]"
		}
		if parsed.Fragment != "" {
			parsed.Fragment = "[REDACTED]"
		}
		return parsed.String()
	}
	for _, marker := range []string{"?", "#"} {
		if i := strings.Index(value, marker); i >= 0 {
			return value[:i] + marker + "[REDACTED]"
		}
	}
	return value
}
