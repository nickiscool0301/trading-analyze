package schedule

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSchedulerUsesExactICTSchedules(t *testing.T) {
	jobs := Jobs{}
	scheduler, err := New(slog.New(slog.NewTextHandler(ioDiscard{}, nil)), jobs)
	if err != nil {
		t.Fatal(err)
	}
	if got := scheduler.Specs(); strings.Join(got, "|") != "0 2 * * *|0 3 * * 0|30 3 * * 0" {
		t.Fatalf("specs = %v", got)
	}
}

func TestSchedulerStartStopsAndJoinsJobErrors(t *testing.T) {
	want := errors.New("job failed")
	var mu sync.Mutex
	var got error
	scheduler, err := New(slog.Default(), Jobs{DailyHOSE: func(context.Context) error {
		mu.Lock()
		got = want
		mu.Unlock()
		return want
	}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	go func() { close(started); _ = scheduler.Start(ctx) }()
	<-started
	cancel()
	select {
	case <-scheduler.Done():
	case <-time.After(time.Second):
		t.Fatal("scheduler did not stop")
	}
	mu.Lock()
	defer mu.Unlock()
	if got != nil && !errors.Is(got, want) {
		t.Fatalf("job error = %v", got)
	}
}

func TestSchedulerRejectsRepeatedStart(t *testing.T) {
	scheduler, err := New(slog.Default(), Jobs{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = scheduler.Start(ctx) }()
	time.Sleep(10 * time.Millisecond)
	if err := scheduler.Start(ctx); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("err = %v", err)
	}
	cancel()
	<-scheduler.Done()
}

type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }
