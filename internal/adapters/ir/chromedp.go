package ir

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"time"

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
	allocOpts = append(allocOpts, chromedp.Flag("incognito", true), chromedp.Flag("disable-extensions", true), chromedp.Flag("disable-sync", true), chromedp.Flag("disable-features", "DownloadBubble,PasswordManagerOnboarding"), chromedp.Flag("disable-save-password-bubble", true), chromedp.Flag("password-store", "basic"), chromedp.Flag("download.default_directory", "/dev/null"))
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, allocOpts...)
	defer allocCancel()
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	defer browserCancel()
	var html string
	idle := networkIdleSignal(browserCtx)
	if err := chromedp.Run(browserCtx, network.Enable(), chromedp.Navigate(rawURL), chromedp.WaitReady("body")); err != nil {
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
	allocOpts = append(allocOpts, chromedp.Flag("incognito", true), chromedp.Flag("disable-extensions", true), chromedp.Flag("disable-sync", true), chromedp.Flag("disable-features", "DownloadBubble,PasswordManagerOnboarding"), chromedp.Flag("disable-save-password-bubble", true), chromedp.Flag("password-store", "basic"), chromedp.Flag("download.default_directory", "/dev/null"))
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, allocOpts...)
	defer allocCancel()
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	defer browserCancel()
	var bodies [][]byte
	var bodiesMu sync.Mutex
	chromedp.ListenTarget(browserCtx, func(event any) {
		response, ok := event.(*network.EventResponseReceived)
		if !ok || !pattern.MatchString(response.Response.URL) {
			return
		}
		body, err := network.GetResponseBody(response.RequestID).Do(browserCtx)
		if err == nil {
			bodiesMu.Lock()
			bodies = append(bodies, body)
			bodiesMu.Unlock()
		}
	})
	idle := networkIdleSignal(browserCtx)
	if err := chromedp.Run(browserCtx, network.Enable(), chromedp.Navigate(rawURL), chromedp.WaitReady("body")); err != nil {
		return nil, err
	}
	select {
	case <-idle:
	case <-browserCtx.Done():
		return nil, browserCtx.Err()
	}
	bodiesMu.Lock()
	defer bodiesMu.Unlock()
	return append([][]byte(nil), bodies...), nil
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
