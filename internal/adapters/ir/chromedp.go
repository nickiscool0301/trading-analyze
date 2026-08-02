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
	browserCtx, browserCancel := chromedp.NewContext(allocCtx, chromedp.WithNewBrowserContext())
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
	browserCtx, browserCancel := chromedp.NewContext(allocCtx, chromedp.WithNewBrowserContext())
	defer browserCancel()
	var bodies [][]byte
	var bodiesMu sync.Mutex
	matching := make(map[network.RequestID]bool)
	var matchingMu sync.Mutex
	var captures sync.WaitGroup
	var captureErrors []string
	chromedp.ListenTarget(browserCtx, func(event any) {
		var requestID network.RequestID
		var failed error
		switch event := event.(type) {
		case *network.EventResponseReceived:
			if !pattern.MatchString(event.Response.URL) {
				return
			}
			matchingMu.Lock()
			matching[event.RequestID] = true
			matchingMu.Unlock()
			return
		case *network.EventLoadingFinished:
			requestID = event.RequestID
		case *network.EventLoadingFailed:
			requestID = event.RequestID
			failed = fmt.Errorf("network load failed: %s", event.ErrorText)
		default:
			return
		}
		matchingMu.Lock()
		if !matching[requestID] {
			matchingMu.Unlock()
			return
		}
		delete(matching, requestID)
		matchingMu.Unlock()
		captures.Add(1)
		go func() {
			defer captures.Done()
			if failed != nil {
				bodiesMu.Lock()
				captureErrors = append(captureErrors, requestID.String()+": "+failed.Error())
				bodiesMu.Unlock()
				return
			}
			body, err := network.GetResponseBody(requestID).Do(browserCtx)
			bodiesMu.Lock()
			defer bodiesMu.Unlock()
			if err != nil {
				captureErrors = append(captureErrors, requestID.String()+": "+err.Error())
				return
			}
			bodies = append(bodies, body)
		}()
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
	captures.Wait()
	matchingMu.Lock()
	for requestID := range matching {
		captureErrors = append(captureErrors, requestID.String()+": response body capture did not complete")
	}
	matchingMu.Unlock()
	bodiesMu.Lock()
	defer bodiesMu.Unlock()
	if len(captureErrors) > 0 {
		sort.Strings(captureErrors)
		return nil, errors.New(strings.Join(captureErrors, "; "))
	}
	return append([][]byte(nil), bodies...), nil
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
		browserContextID := chromedp.FromContext(ctx).BrowserContextID
		return browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorDeny).WithBrowserContextID(browserContextID).Do(ctx)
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
