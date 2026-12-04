// Package client is a polite HTTP client for the bigbang.rs site: it limits the
// request rate, retries transient errors, and detects Cloudflare challenges.
package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/dusansimic/bigbang-cli/internal/buildinfo"
)

// Defaults of the client options.
const (
	DefaultBaseURL      = "https://www.bigbang.rs"
	DefaultTimeout      = 20 * time.Second
	DefaultMaxRetries   = 3
	DefaultMaxBodyBytes = 10 << 20
	DefaultBurst        = 2
	maxRetryAfter       = 60 * time.Second
	acceptLanguage      = "sr-RS"
)

// DefaultBackoff is the wait time before each retry.
var DefaultBackoff = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}

// ErrBlocked means the site (Cloudflare) blocked the request. It is not retried.
var ErrBlocked = errors.New("client: request blocked by site protection")

// ErrForeignHost means the URL points to a host other than the site.
var ErrForeignHost = errors.New("client: URL is not on the site host")

// ErrBodyTooLarge means the response body is larger than the limit.
var ErrBodyTooLarge = errors.New("client: response body too large")

// StatusError is returned for a non-2xx HTTP status.
type StatusError struct {
	StatusCode int
	URL        string
	Body       string // first bytes of the body
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("client: GET %s: HTTP %d", e.URL, e.StatusCode)
}

// BlockedError is returned when a block is detected. It matches ErrBlocked.
type BlockedError struct {
	StatusCode int
	URL        string
}

func (e *BlockedError) Error() string {
	return fmt.Sprintf("client: GET %s: HTTP %d: blocked by site protection (challenge)", e.URL, e.StatusCode)
}

func (e *BlockedError) Unwrap() error { return ErrBlocked }

// Options configure a Client. Zero values select the defaults.
type Options struct {
	BaseURL   string        // default DefaultBaseURL
	UserAgent string        // default "bigbang-cli/<version>"
	RPS       float64       // requests per second, default 1; negative = no limit
	Burst     int           // default 2
	Timeout   time.Duration // per request, default 20 s
	// MaxRetries is the number of retries after the first attempt. Zero selects
	// the default (3). A negative value disables retries.
	MaxRetries   int
	Backoff      []time.Duration // wait before retry n, default 1 s, 2 s, 4 s
	MaxBodyBytes int64           // default 10 MB

	// Transport replaces the HTTP transport (for tests).
	Transport http.RoundTripper
	// Sleep waits for d or until ctx ends. Tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error
	// Now returns the current time. Tests replace it.
	Now func() time.Time
}

// Client sends GET requests to one site.
type Client struct {
	base       *url.URL
	userAgent  string
	http       *http.Client
	limiter    *rate.Limiter
	maxRetries int
	backoff    []time.Duration
	maxBody    int64
	sleep      func(ctx context.Context, d time.Duration) error
	now        func() time.Time
}

// New builds a Client.
func New(opts Options) (*Client, error) {
	baseRaw := opts.BaseURL
	if baseRaw == "" {
		baseRaw = DefaultBaseURL
	}
	base, err := url.Parse(strings.TrimRight(baseRaw, "/"))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("client: invalid base URL %q", baseRaw)
	}

	c := &Client{
		base:       base,
		userAgent:  opts.UserAgent,
		maxRetries: opts.MaxRetries,
		backoff:    opts.Backoff,
		maxBody:    opts.MaxBodyBytes,
		sleep:      opts.Sleep,
		now:        opts.Now,
	}
	if c.userAgent == "" {
		c.userAgent = "bigbang-cli/" + buildinfo.Version
	}
	switch {
	case c.maxRetries == 0:
		c.maxRetries = DefaultMaxRetries
	case c.maxRetries < 0:
		c.maxRetries = 0
	}
	if len(c.backoff) == 0 {
		c.backoff = DefaultBackoff
	}
	if c.maxBody <= 0 {
		c.maxBody = DefaultMaxBodyBytes
	}
	if c.sleep == nil {
		c.sleep = sleepContext
	}
	if c.now == nil {
		c.now = time.Now
	}

	rps := opts.RPS
	if rps == 0 {
		rps = 1
	}
	burst := opts.Burst
	if burst <= 0 {
		burst = DefaultBurst
	}
	if rps < 0 {
		c.limiter = rate.NewLimiter(rate.Inf, burst)
	} else {
		c.limiter = rate.NewLimiter(rate.Limit(rps), burst)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("client: cookie jar: %w", err)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	c.http = &http.Client{Jar: jar, Timeout: timeout, Transport: opts.Transport}
	return c, nil
}

// BaseURL returns the site origin without a trailing slash.
func (c *Client) BaseURL() string { return c.base.String() }

// RewriteURL moves a www.bigbang.rs or bigbang.rs URL to the base URL of the
// client. Path and query stay the same. Other URLs are returned as they are.
func (c *Client) RewriteURL(u string) string {
	parsed, err := url.Parse(strings.TrimSpace(u))
	if err != nil || parsed.Host == "" {
		return u
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "www.bigbang.rs" && host != "bigbang.rs" {
		return u
	}
	parsed.Scheme = c.base.Scheme
	parsed.Host = c.base.Host
	return parsed.String()
}

// Get requests path (or a full bigbang.rs URL) with extra query values and
// returns the body.
func (c *Client) Get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	target, err := c.resolve(path, query)
	if err != nil {
		return nil, err
	}

	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			wait := c.waitTime(attempt-1, lastErr)
			if err := c.sleep(ctx, wait); err != nil {
				return nil, err
			}
		}
		body, err := c.once(ctx, target)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retryable(err) || ctx.Err() != nil {
			return nil, err
		}
	}
	return nil, lastErr
}

func (c *Client) resolve(path string, query url.Values) (string, error) {
	ref, err := url.Parse(c.RewriteURL(path))
	if err != nil {
		return "", fmt.Errorf("client: invalid path %q: %w", path, err)
	}
	full := c.base.ResolveReference(ref)
	if !strings.EqualFold(full.Host, c.base.Host) {
		return "", fmt.Errorf("%w: %q", ErrForeignHost, path)
	}
	if len(query) > 0 {
		q := full.Query()
		for k, vs := range query {
			for _, v := range vs {
				q.Add(k, v)
			}
		}
		full.RawQuery = q.Encode()
	}
	return full.String(), nil
}

// retryAfterError carries a wait hint from the server.
type retryAfterError struct {
	err   error
	after time.Duration
}

func (e *retryAfterError) Error() string { return e.err.Error() }
func (e *retryAfterError) Unwrap() error { return e.err }

func (c *Client) waitTime(retry int, last error) time.Duration {
	var ra *retryAfterError
	if errors.As(last, &ra) && ra.after > 0 {
		return min(ra.after, maxRetryAfter)
	}
	if retry >= len(c.backoff) {
		return c.backoff[len(c.backoff)-1]
	}
	return c.backoff[retry]
}

func retryable(err error) bool {
	if errors.Is(err, ErrBlocked) || errors.Is(err, ErrBodyTooLarge) ||
		errors.Is(err, context.Canceled) {
		return false
	}
	var se *StatusError
	if errors.As(err, &se) {
		return se.StatusCode == http.StatusTooManyRequests || se.StatusCode >= 500
	}
	return true // network errors, timeouts
}

func (c *Client) once(ctx context.Context, target string) ([]byte, error) {
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, fmt.Errorf("client: rate limiter: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("client: build request: %w", err)
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept-Language", acceptLanguage)
	req.Header.Set("Accept", "text/html,application/json;q=0.9,*/*;q=0.8")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("client: GET %s: %w", target, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("client: read body of %s: %w", target, err)
	}
	if int64(len(body)) > c.maxBody {
		return nil, fmt.Errorf("%w: %s (limit %d bytes)", ErrBodyTooLarge, target, c.maxBody)
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return body, nil
	}
	if isBlock(resp, body) {
		return nil, &BlockedError{StatusCode: resp.StatusCode, URL: target}
	}
	var statusErr error = &StatusError{StatusCode: resp.StatusCode, URL: target, Body: snippet(body)}
	if after := c.parseRetryAfter(resp.Header.Get("Retry-After")); after > 0 {
		statusErr = &retryAfterError{err: statusErr, after: after}
	}
	return nil, statusErr
}

func isBlock(resp *http.Response, body []byte) bool {
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusServiceUnavailable {
		return false
	}
	if resp.Header.Get("Cf-Mitigated") != "" {
		return true
	}
	return bytes.Contains(body, []byte("Just a moment")) || bytes.Contains(body, []byte("cf-chl"))
}

func (c *Client) parseRetryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		return time.Duration(max(secs, 0)) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(c.now()), 0)
	}
	return 0
}

func snippet(b []byte) string {
	const limit = 200
	if len(b) > limit {
		b = b[:limit]
	}
	return string(b)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
