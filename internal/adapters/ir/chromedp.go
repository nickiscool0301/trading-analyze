package ir

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

type ChromedpRenderer struct{ Timeout time.Duration }

func (r ChromedpRenderer) HTML(ctx context.Context, rawURL string) (string, error) {
	if r.Timeout <= 0 {
		r.Timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	allocOpts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	allocOpts = append(allocOpts, browserFlags()...)
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, allocOpts...)
	defer allocCancel()
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	defer browserCancel()
	var html string
	idle := networkIdleSignal(browserCtx)
	if err := chromedp.Run(browserCtx, denyDownloads(), network.Enable(), chromedp.Navigate(rawURL), chromedp.WaitReady("body")); err != nil {
		return "", err
	}
	select {
	case <-idle:
	case <-browserCtx.Done():
		return "", browserCtx.Err()
	}
	if err := chromedp.Run(browserCtx, chromedp.OuterHTML("html", &html)); err != nil {
		return "", err
	}
	return html, nil
}

func (r ChromedpRenderer) CaptureJSON(ctx context.Context, rawURL string, pattern *regexp.Regexp) ([][]byte, error) {
	if pattern == nil {
		return nil, errors.New("nil response pattern")
	}
	if r.Timeout <= 0 {
		r.Timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	allocOpts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	allocOpts = append(allocOpts, browserFlags()...)
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, allocOpts...)
	defer allocCancel()
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	defer browserCancel()
	capture := newResponseCaptureState()
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Second)
	defer cleanupCancel()
	defer func() { _ = capture.stopAndWait(cleanupCtx) }()
	chromedp.ListenTarget(browserCtx, func(event any) {
		switch event := event.(type) {
		case *network.EventResponseReceived:
			capture.responseReceived(event.RequestID.String(), pattern.MatchString(event.Response.URL) && event.Response.Status >= 200 && event.Response.Status < 300 && event.Response.Status != 204)
		case *network.EventLoadingFinished:
			requestID := event.RequestID.String()
			capture.loadingFinished(requestID, func() ([]byte, error) {
				state := chromedp.FromContext(browserCtx)
				if state == nil || state.Target == nil {
					return nil, errors.New("chromedp target is not initialized")
				}
				return network.GetResponseBody(event.RequestID).Do(cdp.WithExecutor(browserCtx, state.Target))
			})
		case *network.EventLoadingFailed:
			capture.loadingFailed(event.RequestID.String(), fmt.Errorf("network load failed: %s", event.ErrorText))
		}
	})
	idle := networkIdleSignal(browserCtx)
	if err := chromedp.Run(browserCtx, denyDownloads(), network.Enable(), chromedp.Navigate(rawURL), chromedp.WaitReady("body")); err != nil {
		return nil, err
	}
	select {
	case <-idle:
	case <-browserCtx.Done():
		return nil, browserCtx.Err()
	}
	if err := capture.stopAndWait(browserCtx); err != nil {
		return nil, err
	}
	return capture.result()
}

type responseCaptureState struct {
	mu        sync.Mutex
	accepting bool
	pending   map[string]struct{}
	active    int
	done      chan struct{}
	doneOnce  sync.Once
	bodies    map[string][]byte
	errors    map[string]string
}

func newResponseCaptureState() *responseCaptureState {
	return &responseCaptureState{accepting: true, pending: make(map[string]struct{}), done: make(chan struct{}), bodies: make(map[string][]byte), errors: make(map[string]string)}
}

func (s *responseCaptureState) responseReceived(id string, matches bool) {
	if !matches {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.accepting {
		s.pending[id] = struct{}{}
	}
}

func (s *responseCaptureState) loadingFinished(id string, retrieve func() ([]byte, error)) {
	s.mu.Lock()
	if !s.accepting {
		s.mu.Unlock()
		return
	}
	if _, ok := s.pending[id]; !ok {
		s.mu.Unlock()
		return
	}
	delete(s.pending, id)
	s.active++
	s.mu.Unlock()
	go func() {
		body, err := retrieve()
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			s.errors[id] = err.Error()
		} else {
			s.bodies[id] = body
		}
		s.active--
		s.finishIfQuiescentLocked()
	}()
}

func (s *responseCaptureState) loadingFailed(id string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.accepting {
		return
	}
	if _, ok := s.pending[id]; !ok {
		return
	}
	delete(s.pending, id)
	s.errors[id] = err.Error()
}

func (s *responseCaptureState) stopAndWait(ctx context.Context) error {
	s.mu.Lock()
	s.accepting = false
	for id := range s.pending {
		s.errors[id] = "response body capture did not complete"
		delete(s.pending, id)
	}
	s.finishIfQuiescentLocked()
	done := s.done
	s.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *responseCaptureState) finishIfQuiescentLocked() {
	if !s.accepting && s.active == 0 {
		s.doneOnce.Do(func() { close(s.done) })
	}
}

func (s *responseCaptureState) result() ([][]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.bodies))
	for id := range s.bodies {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	bodies := make([][]byte, 0, len(ids))
	for _, id := range ids {
		bodies = append(bodies, append([]byte(nil), s.bodies[id]...))
	}
	if len(s.errors) == 0 {
		return bodies, nil
	}
	errorsByID := make([]string, 0, len(s.errors))
	for id, err := range s.errors {
		errorsByID = append(errorsByID, id+": "+err)
	}
	sort.Strings(errorsByID)
	return nil, errors.New(strings.Join(errorsByID, "; "))
}

func browserFlags() []chromedp.ExecAllocatorOption {
	return []chromedp.ExecAllocatorOption{
		chromedp.Flag("incognito", true),
		chromedp.Flag("disable-extensions", true),
		chromedp.Flag("disable-sync", true),
		chromedp.Flag("disable-autofill", true),
		chromedp.Flag("disable-autofill-key-generation", true),
		chromedp.Flag("disable-features", "DownloadBubble,PasswordManagerOnboarding,AutofillServerCommunication"),
		chromedp.Flag("disable-save-password-bubble", true),
		chromedp.Flag("password-store", "basic"),
		chromedp.Flag("download.default_directory", "/dev/null"),
	}
}

func denyDownloads() chromedp.Action {
	return chromedp.ActionFunc(func(ctx context.Context) error {
		state := chromedp.FromContext(ctx)
		if state == nil || state.Browser == nil {
			return errors.New("chromedp browser is not initialized")
		}
		action := browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorDeny)
		if state.BrowserContextID != "" {
			action = action.WithBrowserContextID(state.BrowserContextID)
		}
		return action.Do(cdp.WithExecutor(ctx, state.Browser))
	})
}

func networkIdleSignal(ctx context.Context) <-chan struct{} {
	idle := make(chan struct{})
	var mu sync.Mutex
	var pending int
	started := false
	var timer *time.Timer
	var once sync.Once
	schedule := func() {
		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(500*time.Millisecond, func() {
			mu.Lock()
			defer mu.Unlock()
			if started && pending == 0 {
				once.Do(func() { close(idle) })
			}
		})
	}
	chromedp.ListenTarget(ctx, func(event any) {
		mu.Lock()
		defer mu.Unlock()
		switch event.(type) {
		case *network.EventRequestWillBeSent:
			started = true
			pending++
			if timer != nil {
				timer.Stop()
			}
		case *network.EventLoadingFinished, *network.EventLoadingFailed:
			if pending > 0 {
				pending--
			}
			if started && pending == 0 {
				schedule()
			}
		}
	})
	return idle
}
