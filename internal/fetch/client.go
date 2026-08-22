package fetch

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
	"trading-analyze/internal/config"
	"trading-analyze/internal/logging"
)

type Response struct {
	Body        io.ReadCloser
	StatusCode  int
	FinalURL    string
	Headers     http.Header
	NotModified bool
}

type Request struct {
	URL           string
	ETag          string
	ModifiedSince string
	Headers       http.Header
}

type Option func(*Client)

const maxDrainBytes = 64 << 10

type allowedHostsKey struct{}

func WithAllowedHosts(ctx context.Context, hosts []string) context.Context {
	copyHosts := append([]string(nil), hosts...)
	return context.WithValue(ctx, allowedHostsKey{}, copyHosts)
}

func WithSourceHosts(ctx context.Context, seedURL string, artifactHosts []string) context.Context {
	hosts := append([]string(nil), artifactHosts...)
	if seed, err := url.Parse(seedURL); err == nil && seed.Hostname() != "" {
		hosts = append(hosts, seed.Hostname())
	}
	return WithAllowedHosts(ctx, hosts)
}

func allowedHosts(ctx context.Context) map[string]struct{} {
	result := make(map[string]struct{})
	if hosts, ok := ctx.Value(allowedHostsKey{}).([]string); ok {
		for _, host := range hosts {
			result[normalizeHostName(host)] = struct{}{}
		}
	}
	return result
}

func WithHTTPClient(client *http.Client) Option {
	return func(c *Client) {
		if client == nil {
			return
		}
		copy := *client
		if copy.Timeout == 0 {
			copy.Timeout = 30 * time.Second
		}
		copy.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
		c.httpClient = &copy
	}
}
func WithMaxAttempts(n int) Option {
	return func(c *Client) {
		if n > 0 {
			c.maxAttempts = n
		}
	}
}
func WithBackoff(d time.Duration) Option {
	return func(c *Client) {
		if d >= 0 {
			c.backoff = d
		}
	}
}
func WithJitter(fn func(time.Duration) time.Duration) Option {
	return func(c *Client) { c.jitter = fn }
}
func WithSleep(fn func(context.Context, time.Duration) error) Option {
	return func(c *Client) { c.sleep = fn }
}
func WithNow(fn func() time.Time) Option { return func(c *Client) { c.now = fn } }
func WithRobotsRetryWindow(d time.Duration) Option {
	return func(c *Client) {
		if d >= 0 {
			c.robotsRetryWindow = d
		}
	}
}
func WithRobotsDisabled() Option              { return func(c *Client) { c.robotsDisabled = true } }
func WithRobotsUserAgent(agent string) Option { return func(c *Client) { c.userAgent = agent } }
func WithLogger(logger *slog.Logger) Option {
	return func(c *Client) {
		if logger != nil {
			c.logger = logger
		}
	}
}

type hostState struct {
	limiter *rate.Limiter
	sem     chan struct{}
}

type Client struct {
	httpClient         *http.Client
	userAgent          string
	perHostRPS         int
	perHostConcurrency int
	maxAttempts        int
	backoff            time.Duration
	jitter             func(time.Duration) time.Duration
	sleep              func(context.Context, time.Duration) error
	now                func() time.Time
	robotsRetryWindow  time.Duration
	robotsDisabled     bool
	hostsMu            sync.Mutex
	hosts              map[string]*hostState
	robots             map[string]robotsEntry
	robotsFlights      map[string]*robotsFlight
	maxRedirects       int
	logger             *slog.Logger
}

func New(cfg config.Config, options ...Option) *Client {
	rps := cfg.PerHostRPS
	if rps <= 0 {
		rps = 1
	}
	client := &Client{
		httpClient: http.DefaultClient,
		userAgent:  "trading-analyze/1.0 (+" + cfg.CrawlerContact + ")",
		perHostRPS: rps, perHostConcurrency: 1,
		maxAttempts: 3, backoff: time.Second, robotsRetryWindow: time.Hour,
		now: time.Now, hosts: make(map[string]*hostState), robots: make(map[string]robotsEntry), robotsFlights: make(map[string]*robotsFlight), maxRedirects: 10,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	defaultHTTPClient := *http.DefaultClient
	if defaultHTTPClient.Timeout == 0 {
		defaultHTTPClient.Timeout = 30 * time.Second
	}
	defaultHTTPClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	client.httpClient = &defaultHTTPClient
	client.jitter = func(d time.Duration) time.Duration {
		if d <= 0 {
			return 0
		}
		return time.Duration(rand.Int63n(int64(d)/2 + 1))
	}
	client.sleep = sleepContext
	for _, option := range options {
		option(client)
	}
	return client
}

func (c *Client) Get(ctx context.Context, rawURL string) (Response, error) {
	return c.GetConditional(ctx, Request{URL: rawURL})
}

func (c *Client) GetWithHeaders(ctx context.Context, rawURL string, headers http.Header) (Response, error) {
	return c.GetConditional(ctx, Request{URL: rawURL, Headers: headers})
}

func (c *Client) GetConditional(ctx context.Context, request Request) (Response, error) {
	logger := logging.Logger(ctx, c.logger)
	logger.Info("fetch started", "url", logging.SafeURL(request.URL))
	target, err := validateURL(request.URL)
	if err != nil {
		return Response{}, err
	}
	headers := make(http.Header)
	for key, values := range request.Headers {
		for _, value := range values {
			headers.Add(key, value)
		}
	}
	if request.ETag != "" {
		headers.Set("If-None-Match", request.ETag)
	}
	if request.ModifiedSince != "" {
		headers.Set("If-Modified-Since", request.ModifiedSince)
	}
	for attempt := 1; attempt <= c.maxAttempts; attempt++ {
		response, err := c.doRequest(ctx, target, headers)
		if err == nil {
			logger.Info("fetch completed", "url", logging.SafeURL(request.URL), "status", response.StatusCode, "attempt", attempt)
			return response, nil
		}
		logger.Warn("fetch failed", "url", logging.SafeURL(request.URL), "error_class", string(ClassOf(err)), "attempt", attempt)
		if ClassOf(err) != ErrorTransient || attempt == c.maxAttempts {
			return Response{}, err
		}
		if errors.Is(err, errorsRobotsUnavailable) {
			return Response{}, err
		}
		delay := exponentialBackoff(c.backoff, attempt)
		if retryAfter, ok := retryAfterFromError(err, c.now()); ok && retryAfter > delay {
			delay = retryAfter
		}
		if c.jitter != nil {
			if jitter := c.jitter(delay); jitter > 0 {
				delay += jitter
			}
		}
		if err := c.sleep(ctx, delay); err != nil {
			return Response{}, err
		}
	}
	return Response{}, newClassifiedError(ErrorTransient, context.Canceled)
}

type responseError struct {
	err        error
	retryAfter string
	statusCode int
}

func (e *responseError) Error() string { return e.err.Error() }
func (e *responseError) Unwrap() error { return e.err }
func retryAfterFromError(err error, now time.Time) (time.Duration, bool) {
	var responseErr *responseError
	if !errors.As(err, &responseErr) {
		return 0, false
	}
	return parseRetryAfter(responseErr.retryAfter, now)
}

func (c *Client) doRequest(ctx context.Context, target *url.URL, headers http.Header) (Response, error) {
	return c.doRequestHops(ctx, target, headers, true)
}

func (c *Client) doRequestHops(ctx context.Context, target *url.URL, headers http.Header, checkRobots bool) (Response, error) {
	robotsHost := normalizeHost(target)
	policy := allowedHosts(ctx)
	hopHeaders := headers
	for redirects := 0; ; redirects++ {
		if len(policy) > 0 {
			if _, ok := policy[robotsHost]; !ok {
				return Response{}, ErrInvalidURL
			}
		}
		if checkRobots {
			if err := c.checkRobots(ctx, target); err != nil {
				return Response{}, err
			}
		}
		response, err := c.doRequestRaw(ctx, target, hopHeaders)
		if err != nil {
			return Response{}, err
		}
		if response.StatusCode == http.StatusNotModified {
			return response, nil
		}
		location := response.Headers.Get("Location")
		if response.StatusCode >= 300 && response.StatusCode < 400 && location != "" {
			if redirects >= c.maxRedirects {
				_ = drainAndClose(response.Body)
				return Response{}, newClassifiedError(ErrorPermanent, errors.New("redirect limit exceeded"))
			}
			next, resolveErr := resolveRedirect(target, location)
			_ = drainAndClose(response.Body)
			if resolveErr != nil {
				return Response{}, resolveErr
			}
			if !checkRobots && normalizeHost(next) != robotsHost {
				return Response{}, ErrInvalidURL
			}
			if normalizeHost(next) != normalizeHost(target) {
				hopHeaders = cloneHeadersWithoutConditionals(hopHeaders)
			}
			target = next
			robotsHost = normalizeHost(target)
			continue
		}
		if !checkRobots {
			return response, nil
		}
		if response.StatusCode >= 200 && response.StatusCode < 400 {
			return response, nil
		}
		bodyErr := &responseError{
			err:        newClassifiedError(classifyStatus(response.StatusCode), errors.New(http.StatusText(response.StatusCode))),
			retryAfter: response.Headers.Get("Retry-After"),
			statusCode: response.StatusCode,
		}
		_ = drainAndClose(response.Body)
		return Response{}, bodyErr
	}
}

func (c *Client) doRequestRaw(ctx context.Context, target *url.URL, headers http.Header) (Response, error) {
	state := c.hostState(target)
	if err := state.limiter.Wait(ctx); err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, newClassifiedError(ErrorTransient, err)
	}
	select {
	case state.sem <- struct{}{}:
	case <-ctx.Done():
		return Response{}, ctx.Err()
	}
	release := func() { <-state.sem }
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		release()
		return Response{}, newClassifiedError(ErrorPermanent, err)
	}
	request.Header.Set("User-Agent", c.userAgent)
	for key, values := range headers {
		request.Header[key] = append([]string(nil), values...)
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		release()
		if isTLSError(err) {
			return Response{}, newClassifiedError(ErrorTLS, err)
		}
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		if isTransientNetworkError(err) {
			return Response{}, newClassifiedError(ErrorTransient, err)
		}
		return Response{}, newClassifiedError(ErrorPermanent, err)
	}
	finalURL := target.String()
	if response.Request != nil && response.Request.URL != nil {
		finalURL = response.Request.URL.String()
	}
	if response.StatusCode == http.StatusNotModified {
		_ = drainAndClose(response.Body)
		release()
		return Response{StatusCode: response.StatusCode, FinalURL: finalURL, Headers: response.Header.Clone(), NotModified: true}, nil
	}
	return Response{Body: &releaseBody{ReadCloser: response.Body, release: release}, StatusCode: response.StatusCode, FinalURL: finalURL, Headers: response.Header.Clone()}, nil
}

func drainAndClose(body io.ReadCloser) error {
	if body == nil {
		return nil
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(body, maxDrainBytes))
	closeErr := body.Close()
	if readErr != nil {
		return readErr
	}
	return closeErr
}

func resolveRedirect(current *url.URL, location string) (*url.URL, error) {
	next, err := current.Parse(location)
	if err != nil {
		return nil, newClassifiedError(ErrorPermanent, err)
	}
	validated, err := validateURL(next.String())
	if err != nil {
		return nil, err
	}
	if current.Scheme == "https" && validated.Scheme != "https" {
		return nil, ErrInvalidURL
	}
	return validated, nil
}

func cloneHeadersWithoutConditionals(headers http.Header) http.Header {
	clone := headers.Clone()
	clone.Del("If-None-Match")
	clone.Del("If-Modified-Since")
	return clone
}

type releaseBody struct {
	io.ReadCloser
	once    sync.Once
	release func()
}

func (b *releaseBody) Close() error {
	var err error
	b.once.Do(func() { err = b.ReadCloser.Close(); b.release() })
	return err
}

func (c *Client) hostState(target *url.URL) *hostState {
	host := normalizeHost(target)
	c.hostsMu.Lock()
	defer c.hostsMu.Unlock()
	if state := c.hosts[host]; state != nil {
		return state
	}
	state := &hostState{limiter: rate.NewLimiter(rate.Limit(c.perHostRPS), 1), sem: make(chan struct{}, c.perHostConcurrency)}
	c.hosts[host] = state
	return state
}

func validateURL(raw string) (*url.URL, error) {
	target, err := url.Parse(raw)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" || target.User != nil || target.Hostname() == "" {
		return nil, ErrInvalidURL
	}
	return target, nil
}

func normalizeHostName(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
}

func isTLSError(err error) bool {
	var unknown x509.UnknownAuthorityError
	var unknownPtr *x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var hostnamePtr *x509.HostnameError
	var expired x509.CertificateInvalidError
	var expiredPtr *x509.CertificateInvalidError
	return errors.As(err, &unknown) || errors.As(err, &unknownPtr) ||
		errors.As(err, &hostname) || errors.As(err, &hostnamePtr) ||
		errors.As(err, &expired) || errors.As(err, &expiredPtr)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
