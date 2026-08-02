package app

import (
	"context"
	"testing"
	"time"

	"trading-analyze/internal/domain"
)

func TestSourcesNeedBrowserHealthOnlyForBrowserBackedAdapters(t *testing.T) {
	if needsBrowser([]domain.Source{{AdapterKind: domain.AdapterHTML}}) {
		t.Fatal("static sources should not require browser health")
	}
	if !needsBrowser([]domain.Source{{AdapterKind: domain.AdapterBrowser}}) {
		t.Fatal("browser source should require browser health")
	}
	if !needsBrowser([]domain.Source{{AdapterKind: domain.AdapterHOSEDisclosures}}) {
		t.Fatal("HOSE source should require browser health")
	}
}

func TestStartupContextPreservesCallerCancellationAndBoundsWork(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	cancelParent()
	child, cancel := startupContext(parent, time.Second)
	defer cancel()
	if child.Err() != context.Canceled {
		t.Fatalf("child error = %v, want context canceled", child.Err())
	}
	child, cancel = startupContext(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	if child.Err() != context.DeadlineExceeded {
		t.Fatalf("child error = %v, want deadline exceeded", child.Err())
	}
}

func TestLoadSourcesRespectsStartupDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	started := make(chan struct{})
	_, err := loadSources(ctx, func(string) ([]domain.Source, error) {
		close(started)
		time.Sleep(100 * time.Millisecond)
		return nil, nil
	}, "fixture")
	select {
	case <-started:
	default:
		t.Fatal("source loader was not started")
	}
	if err != context.DeadlineExceeded {
		t.Fatalf("loadSources error = %v, want deadline exceeded", err)
	}
}
