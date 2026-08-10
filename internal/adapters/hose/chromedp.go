package hose

import (
	"context"
	"encoding/json"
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
	"trading-analyze/internal/adapters"
)

type ChromedpBrowser struct {
	Timeout     time.Duration
	MaxPages    int
	QuietPeriod time.Duration
}

func (b ChromedpBrowser) Search(ctx context.Context, seedURL, ticker string, window adapters.DateWindow, pattern *regexp.Regexp) ([][]byte, error) {
	if pattern == nil {
		return nil, errors.New("nil response pattern")
	}
	seed, err := validateURL(seedURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(ticker) == "" || window.From.IsZero() || window.To.IsZero() || !validDateWindow(window) {
		return nil, errors.New("invalid HOSE search inputs")
	}
	ctx, cancel := context.WithTimeout(ctx, b.timeout())
	defer cancel()
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, browserFlags()...)
	defer allocCancel()
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	defer browserCancel()
	capture := newJSONCapture(browserCtx, pattern)
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Second)
	defer cleanupCancel()
	defer func() { _ = capture.stop(cleanupCtx) }()

	if err := chromedp.Run(browserCtx, denyDownloads(), network.Enable(), chromedp.Navigate(seed.String()), chromedp.WaitReady("body"), chromedp.Poll(`document.querySelectorAll("input,select,textarea").length > 0`, nil, chromedp.WithPollingTimeout(10*time.Second))); err != nil {
		return nil, fmt.Errorf("HOSE initial browser actions: %w", err)
	}
	initialSignature, err := pageSignature(browserCtx)
	if err != nil {
		return nil, err
	}
	initialCompleted := capture.completedCount()
	capture.beginTransition(initialSignature)
	if err := chromedp.Run(browserCtx, fillSearchForm(ticker, window)); err != nil {
		return nil, fmt.Errorf("HOSE search form: %w", err)
	}
	if err := waitForPageLifecycle(browserCtx, initialSignature, capture, initialCompleted, b.quietPeriod()); err != nil {
		return nil, fmt.Errorf("HOSE initial page lifecycle: %w", err)
	}
	seenPages := map[string]bool{}
	for page := 0; page < b.maxPages(); page++ {
		signature, err := pageSignature(browserCtx)
		if err != nil {
			return nil, err
		}
		if seenPages[signature] {
			break
		}
		seenPages[signature] = true
		completedBeforeClick := capture.completedCount()
		capture.beginTransition(signature)
		clicked, err := clickNextPage(browserCtx)
		if err != nil || !clicked {
			if err != nil {
				return nil, err
			}
			break
		}
		if err := waitForPageLifecycle(browserCtx, signature, capture, completedBeforeClick, b.quietPeriod()); err != nil {
			return nil, fmt.Errorf("HOSE pagination lifecycle: %w", err)
		}
	}
	if err := capture.stop(browserCtx); err != nil {
		return nil, fmt.Errorf("HOSE response capture: %w", err)
	}
	return capture.result()
}

func (b ChromedpBrowser) HTML(ctx context.Context, seedURL string) (string, error) {
	seed, err := validateURL(seedURL)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, b.timeout())
	defer cancel()
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, browserFlags()...)
	defer allocCancel()
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	defer browserCancel()
	var html string
	if err := chromedp.Run(browserCtx, denyDownloads(), network.Enable(), chromedp.Navigate(seed.String()), chromedp.WaitReady("body"), chromedp.OuterHTML("html", &html)); err != nil {
		return "", err
	}
	return html, nil
}

func (b ChromedpBrowser) timeout() time.Duration {
	if b.Timeout > 0 {
		return b.Timeout
	}
	return 30 * time.Second
}
func (b ChromedpBrowser) maxPages() int {
	if b.MaxPages > 0 && b.MaxPages < 100 {
		return b.MaxPages
	}
	return 100
}

func (b ChromedpBrowser) quietPeriod() time.Duration {
	if b.QuietPeriod > 0 {
		return b.QuietPeriod
	}
	return 500 * time.Millisecond
}

func fillSearchForm(ticker string, window adapters.DateWindow) chromedp.Action {
	from, to := searchDateValues(window)
	return chromedp.Evaluate(fmt.Sprintf(searchControlScript(), ticker, from, to), nil)
}

func searchDateValues(window adapters.DateWindow) (string, string) {
	return calendarDateUTC(window.From).Format("02/01/2006"), calendarDateUTC(window.To).Format("02/01/2006")
}

func searchControlScript() string {
	return `(() => {
  const norm = v => (v || "").replace(/[Đđ]/g, "d").normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase().replace(/[^\p{L}\p{N}]+/gu, " ").trim();
  const bounded = el => { const group = el.closest("label,[role=group],fieldset,.form-group,.form-field"); return [el.getAttribute("aria-label"), el.getAttribute("placeholder"), el.getAttribute("name"), el.getAttribute("id"), el.labels && [...el.labels].map(x => x.textContent).join(" "), group && group.textContent.slice(0, 256), el.previousElementSibling && el.previousElementSibling.textContent, el.nextElementSibling && el.nextElementSibling.textContent].join(" "); };
  const visible = el => { const style = getComputedStyle(el), rect = el.getBoundingClientRect(); return style.display !== "none" && style.visibility !== "hidden" && rect.width > 0 && rect.height > 0; };
  const controls = [...document.querySelectorAll("input,select,textarea")].filter(el => !el.disabled && visible(el));
  const score = (el, wanted) => { const aria = norm(el.getAttribute("aria-label")), placeholder = norm(el.getAttribute("placeholder")), label = norm(el.labels && [...el.labels].map(x => x.textContent).join(" ")), local = norm(bounded(el)); if (aria === wanted) return 400; if (placeholder === wanted) return 390; if (label === wanted) return 380; if (local === wanted) return 200; if (local.includes(wanted)) return 100; return 0; };
  const find = (wanted, optional = false) => { const scored = controls.map(el => ({el, score: score(el, wanted)})).filter(x => x.score > 0); if (scored.length === 0) { if (optional) return null; throw new Error("HOSE form control not found: " + wanted); } const best = Math.max(0, ...scored.map(x => x.score)); const matches = scored.filter(x => x.score === best); if (matches.length !== 1) throw new Error("ambiguous HOSE form control: " + wanted); return matches[0].el; };
  const set = (el, value) => {
    if (!el) throw new Error("HOSE search control missing");
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : el instanceof HTMLSelectElement ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
    const setter = Object.getOwnPropertyDescriptor(proto, "value").set;
    setter.call(el, value);
    el.dispatchEvent(new Event("input", {bubbles:true}));
    el.dispatchEvent(new Event("change", {bubbles:true}));
  };
  const ticker = find("ma chung khoan", true); if (ticker) set(ticker, %q); set(find("tu ngay"), %q); set(find("den ngay"), %q);
  const button = [...document.querySelectorAll("button,input[type=submit],[role=button]")].find(el => [norm(el.textContent), norm(el.getAttribute("aria-label")), norm(el.value)].some(v => v === "xem ket qua" || v === "tim kiem"));
  if (!button) throw new Error("HOSE search submit control missing"); button.click();
})()`
}

func pageSignature(ctx context.Context) (string, error) {
	var value string
	if err := chromedp.Run(ctx, chromedp.Evaluate(`document.body ? document.body.innerText : ""`, &value)); err != nil {
		return "", err
	}
	return value, nil
}

func clickNextPage(ctx context.Context) (bool, error) {
	var clicked bool
	if err := chromedp.Run(ctx, chromedp.Evaluate(`(() => {
  const norm = v => (v || "").normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase().replace(/[^\p{L}\p{N}]+/gu, " ").trim();
  const controls = [...document.querySelectorAll("button,a,[role=button]")];
  const next = controls.find(el => { const text = norm(el.getAttribute("aria-label") || el.textContent); return /^(next|sau|>|»)$/.test(text) && !el.disabled && el.getAttribute("aria-disabled") !== "true"; });
  if (!next) return false; next.click(); return true;
})()`, &clicked)); err != nil {
		return false, err
	}
	return clicked, nil
}

func paginationReady(before, after string, matchingResponseComplete bool) bool {
	return before != after && matchingResponseComplete
}

func waitForPageLifecycle(ctx context.Context, before string, capture *jsonCapture, completedBefore uint64, quietPeriod time.Duration) error {
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		signature, err := pageSignature(ctx)
		if err != nil {
			return err
		}
		if err := capture.transitionError(); err != nil {
			return err
		}
		if capture.transitionReady(signature, quietPeriod, completedBefore) {
			return nil
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func browserFlags() []chromedp.ExecAllocatorOption {
	return []chromedp.ExecAllocatorOption{
		chromedp.Flag("incognito", true), chromedp.Flag("disable-extensions", true), chromedp.Flag("disable-sync", true),
		chromedp.Flag("disable-autofill", true), chromedp.Flag("disable-autofill-key-generation", true),
		chromedp.Flag("disable-features", "DownloadBubble,PasswordManagerOnboarding,AutofillServerCommunication"),
		chromedp.Flag("disable-save-password-bubble", true), chromedp.Flag("password-store", "basic"), chromedp.Flag("download.default_directory", "/dev/null"),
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

type jsonCapture struct {
	mu         sync.Mutex
	pattern    *regexp.Regexp
	pending    map[string]struct{}
	bodies     map[string][]byte
	errors     map[string]string
	active     int
	completed  uint64
	transition *transitionState
	accepting  bool
	done       chan struct{}
	doneOnce   sync.Once
}

func newJSONCapture(ctx context.Context, pattern *regexp.Regexp) *jsonCapture {
	c := &jsonCapture{pattern: pattern, pending: map[string]struct{}{}, bodies: map[string][]byte{}, errors: map[string]string{}, accepting: true, done: make(chan struct{}), transition: newTransitionState()}
	chromedp.ListenTarget(ctx, func(event any) {
		switch event := event.(type) {
		case *network.EventResponseReceived:
			c.activity()
			if pattern.MatchString(event.Response.URL) && event.Response.Status >= 200 && event.Response.Status < 300 && event.Response.Status != 204 {
				c.received(event.RequestID.String())
			}
		case *network.EventLoadingFinished:
			c.activity()
			c.finished(event.RequestID.String(), func() ([]byte, error) {
				state := chromedp.FromContext(ctx)
				if state == nil || state.Target == nil {
					return nil, errors.New("chromedp target is not initialized")
				}
				return network.GetResponseBody(event.RequestID).Do(cdp.WithExecutor(ctx, state.Target))
			})
		case *network.EventLoadingFailed:
			c.activity()
			c.failed(event.RequestID.String(), errors.New(event.ErrorText))
		}
	})
	return c
}

func (c *jsonCapture) activity() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.transition != nil {
		c.transition.networkActivityAt(time.Now())
	}
}
func (c *jsonCapture) received(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.transition == nil {
		c.transition = newTransitionState()
	}
	if c.accepting {
		c.pending[id] = struct{}{}
		c.transition.responseReceived(id)
	}
}
func (c *jsonCapture) finished(id string, get func() ([]byte, error)) {
	c.mu.Lock()
	if !c.accepting {
		c.mu.Unlock()
		return
	}
	if _, ok := c.pending[id]; !ok {
		c.mu.Unlock()
		return
	}
	delete(c.pending, id)
	c.active++
	c.mu.Unlock()
	go func() {
		body, err := get()
		c.mu.Lock()
		defer c.mu.Unlock()
		if err != nil {
			c.errors[id] = err.Error()
			c.transition.bodyFailed(id, err)
		} else if !json.Valid(body) {
			c.errors[id] = "malformed JSON response"
			c.transition.bodyFailed(id, errors.New("malformed JSON response"))
		} else {
			c.bodies[id] = body
			c.transition.bodyFinished(id)
		}
		c.completed++
		c.active--
		c.closeWhenReady()
	}()
}

func (c *jsonCapture) completedCount() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.completed
}
func (c *jsonCapture) failed(id string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.pending[id]; ok {
		delete(c.pending, id)
		c.errors[id] = err.Error()
		c.transition.loadingFailed(id, err)
		c.completed++
	}
}

func (c *jsonCapture) beginTransition(before string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.transition.begin(before)
}

func (c *jsonCapture) transitionReady(after string, quietPeriod time.Duration, completedBefore uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.transition == nil {
		return false
	}
	return c.transition.readyAt(after, time.Now(), quietPeriod) && (c.completed > completedBefore || len(c.transition.responses) == 0)
}

func (c *jsonCapture) transitionError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.transition.error()
}
func (c *jsonCapture) stop(ctx context.Context) error {
	c.mu.Lock()
	c.accepting = false
	for id := range c.pending {
		c.errors[id] = "response body capture did not complete"
		delete(c.pending, id)
	}
	c.closeWhenReady()
	done := c.done
	c.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (c *jsonCapture) closeWhenReady() {
	if !c.accepting && c.active == 0 {
		c.doneOnce.Do(func() { close(c.done) })
	}
}
func (c *jsonCapture) result() ([][]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.errors) > 0 {
		keys := make([]string, 0, len(c.errors))
		for id := range c.errors {
			keys = append(keys, id+": "+c.errors[id])
		}
		sort.Strings(keys)
		return nil, errors.New(strings.Join(keys, "; "))
	}
	ids := make([]string, 0, len(c.bodies))
	for id := range c.bodies {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([][]byte, 0, len(ids))
	for _, id := range ids {
		out = append(out, append([]byte(nil), c.bodies[id]...))
	}
	return out, nil
}
