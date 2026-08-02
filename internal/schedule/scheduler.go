package schedule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

type Job func(context.Context) error
type Jobs struct{ DailyHOSE, WeeklyIssuerIR, WeeklyReconcile Job }

type Scheduler struct {
	cron      *cron.Cron
	jobs      Jobs
	logger    *slog.Logger
	done      chan struct{}
	closeOnce sync.Once
	doneOnce  sync.Once
	ctxMu     sync.RWMutex
	ctx       context.Context
	startMu   sync.Mutex
	started   bool
}

var specs = []string{"0 2 * * *", "0 3 * * 0", "30 3 * * 0"}
var ErrAlreadyStarted = errors.New("scheduler already started")

func New(logger *slog.Logger, jobs Jobs) (*Scheduler, error) {
	if logger == nil {
		logger = slog.Default()
	}
	adapter := cron.PrintfLogger(slogWriter{logger: logger})
	c := cron.New(cron.WithLocation(mustICT()), cron.WithChain(cron.SkipIfStillRunning(adapter)))
	s := &Scheduler{cron: c, jobs: jobs, logger: logger, done: make(chan struct{})}
	for i, job := range []Job{jobs.DailyHOSE, jobs.WeeklyIssuerIR, jobs.WeeklyReconcile} {
		if job == nil {
			continue
		}
		if _, err := c.AddFunc(specs[i], s.wrap(job, specs[i])); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Scheduler) Specs() []string { return append([]string(nil), specs...) }
func (s *Scheduler) Start(ctx context.Context) error {
	if ctx == nil {
		return errors.New("nil scheduler context")
	}
	s.startMu.Lock()
	if s.started {
		s.startMu.Unlock()
		return ErrAlreadyStarted
	}
	s.ctxMu.Lock()
	s.ctx = ctx
	s.ctxMu.Unlock()
	s.started = true
	s.startMu.Unlock()
	s.cron.Start()
	defer func() { s.Close(); s.doneOnce.Do(func() { close(s.done) }) }()
	<-ctx.Done()
	return nil
}
func (s *Scheduler) Done() <-chan struct{} { return s.done }
func (s *Scheduler) Close() error          { s.closeOnce.Do(func() { <-s.cron.Stop().Done() }); return nil }
func (s *Scheduler) wrap(job Job, spec string) func() {
	return func() {
		s.ctxMu.RLock()
		ctx := s.ctx
		s.ctxMu.RUnlock()
		if ctx == nil {
			ctx = context.Background()
		}
		if err := job(ctx); err != nil {
			s.logger.Error("scheduled job failed", "schedule", spec, "error", err)
		}
	}
}
func mustICT() *time.Location {
	location, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		panic(err)
	}
	return location
}

type slogWriter struct{ logger *slog.Logger }

func (w slogWriter) Printf(format string, args ...interface{}) {
	w.logger.Info(fmt.Sprintf(format, args...))
}

func (w slogWriter) Info(msg string, args ...interface{}) { w.logger.Info(msg, args...) }
func (w slogWriter) Error(err error, msg string, args ...interface{}) {
	w.logger.Error(msg, append(args, "error", err)...)
}
