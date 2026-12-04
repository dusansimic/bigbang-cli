package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// sleeper records requested waits and does not wait.
type sleeper struct{ waits []time.Duration }

func (s *sleeper) Sleep(_ context.Context, d time.Duration) error {
	s.waits = append(s.waits, d)
	return nil
}

func newTestClient(t *testing.T, srv *httptest.Server, mod func(*Options)) (*Client, *sleeper) {
	t.Helper()
	sl := &sleeper{}
	opts := Options{BaseURL: srv.URL, RPS: -1, Sleep: sl.Sleep}
	if mod != nil {
		mod(&opts)
	}
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	return c, sl
}

func TestGetSuccessHeadersAndQuery(t *testing.T) {
	var gotUA, gotLang, gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotLang = r.Header.Get("User-Agent"), r.Header.Get("Accept-Language")
		gotPath, gotQuery = r.URL.EscapedPath(), r.URL.RawQuery
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()

	c, _ := newTestClient(t, srv, nil)
	body, err := c.Get(context.Background(), "/search", url.Values{"q": {"rtx 5070"}, "page": {"2"}})
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "hello" {
		t.Errorf("body = %q", body)
	}
	if !strings.HasPrefix(gotUA, "bigbang-cli/") {
		t.Errorf("UA = %q", gotUA)
	}
	if gotLang != "sr-RS" {
		t.Errorf("Accept-Language = %q", gotLang)
	}
	if gotPath != "/search" || gotQuery != "page=2&q=rtx+5070" {
		t.Errorf("path/query = %q %q", gotPath, gotQuery)
	}
}

func TestCustomUserAgent(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv, func(o *Options) { o.UserAgent = "custom/1" })
	if _, err := c.Get(context.Background(), "/", nil); err != nil {
		t.Fatal(err)
	}
	if gotUA != "custom/1" {
		t.Errorf("UA = %q", gotUA)
	}
}

func TestGetKeepsEncodedProductPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv, nil)

	want := "/laptopovi/asus-(full-hd.-ssd)-358132"
	for _, in := range []string{
		"/laptopovi/asus-(full-hd.-ssd)-358132",
		"/laptopovi/asus-%28full-hd.-ssd%29-358132",
		"https://www.bigbang.rs/laptopovi/asus-%28full-hd.-ssd%29-358132",
	} {
		gotPath = ""
		if _, err := c.Get(context.Background(), in, nil); err != nil {
			t.Fatal(err)
		}
		if gotPath != want {
			t.Errorf("Get(%q): server path = %q, want %q", in, gotPath, want)
		}
	}
}

func TestCookieJar(t *testing.T) {
	var seen atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ck, err := r.Cookie("PHPSESSID"); err == nil {
			seen.Store(ck.Value)
		}
		http.SetCookie(w, &http.Cookie{Name: "PHPSESSID", Value: "abc"})
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv, nil)
	for range 2 {
		if _, err := c.Get(context.Background(), "/", nil); err != nil {
			t.Fatal(err)
		}
	}
	if seen.Load() != "abc" {
		t.Errorf("cookie not sent back: %v", seen.Load())
	}
}

func TestRetryOn429And5xxThenSuccess(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) <= 2 {
				w.WriteHeader(status)
				return
			}
			_, _ = w.Write([]byte("ok"))
		}))
		c, sl := newTestClient(t, srv, nil)
		body, err := c.Get(context.Background(), "/", nil)
		srv.Close()
		if err != nil || string(body) != "ok" {
			t.Fatalf("status %d: body=%q err=%v", status, body, err)
		}
		if calls.Load() != 3 {
			t.Errorf("status %d: calls = %d, want 3", status, calls.Load())
		}
		if len(sl.waits) != 2 || sl.waits[0] != time.Second || sl.waits[1] != 2*time.Second {
			t.Errorf("status %d: waits = %v, want [1s 2s]", status, sl.waits)
		}
	}
}

func TestRetryExhaustedReturnsStatusError(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("down"))
	}))
	defer srv.Close()
	c, sl := newTestClient(t, srv, nil)
	_, err := c.Get(context.Background(), "/x", nil)
	var se *StatusError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v, want *StatusError", err)
	}
	if se.StatusCode != 503 || se.Body != "down" || !strings.Contains(se.URL, "/x") {
		t.Errorf("StatusError = %+v", se)
	}
	if calls.Load() != 4 {
		t.Errorf("calls = %d, want 4 (1 + 3 retries)", calls.Load())
	}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
	if len(sl.waits) != 3 || sl.waits[0] != want[0] || sl.waits[1] != want[1] || sl.waits[2] != want[2] {
		t.Errorf("waits = %v, want %v", sl.waits, want)
	}
	if !strings.Contains(se.Error(), "503") {
		t.Errorf("Error() = %q", se.Error())
	}
}

func TestNoRetryOn404(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv, nil)
	_, err := c.Get(context.Background(), "/missing", nil)
	var se *StatusError
	if !errors.As(err, &se) || se.StatusCode != 404 {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}

func TestMaxRetriesNegativeDisablesRetry(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(500)
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv, func(o *Options) { o.MaxRetries = -1 })
	if _, err := c.Get(context.Background(), "/", nil); err == nil {
		t.Fatal("want error")
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}

func TestRetryAfterSeconds(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	c, sl := newTestClient(t, srv, nil)
	if _, err := c.Get(context.Background(), "/", nil); err != nil {
		t.Fatal(err)
	}
	if len(sl.waits) != 1 || sl.waits[0] != 7*time.Second {
		t.Errorf("waits = %v, want [7s]", sl.waits)
	}
}

func TestRetryAfterHTTPDateAndCap(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		header string
		want   time.Duration
	}{
		{now.Add(5 * time.Second).UTC().Format(http.TimeFormat), 5 * time.Second},
		{"3600", maxRetryAfter},
		{"garbage", time.Second},
		{now.Add(-time.Hour).UTC().Format(http.TimeFormat), time.Second},
	}
	for _, tc := range cases {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) == 1 {
				w.Header().Set("Retry-After", tc.header)
				w.WriteHeader(503)
				return
			}
		}))
		c, sl := newTestClient(t, srv, func(o *Options) { o.Now = func() time.Time { return now } })
		_, err := c.Get(context.Background(), "/", nil)
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(sl.waits) != 1 || sl.waits[0] != tc.want {
			t.Errorf("Retry-After %q: waits = %v, want [%v]", tc.header, sl.waits, tc.want)
		}
	}
}

func TestBlockDetection(t *testing.T) {
	tests := []struct {
		name   string
		status int
		header string
		body   string
	}{
		{"403 cf-mitigated", 403, "challenge", "x"},
		{"503 just a moment", 503, "", "<title>Just a moment...</title>"},
		{"403 cf-chl body", 403, "", "<script>cf-chl-opt</script>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				if tt.header != "" {
					w.Header().Set("cf-mitigated", tt.header)
				}
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			c, sl := newTestClient(t, srv, nil)
			_, err := c.Get(context.Background(), "/", nil)
			if !errors.Is(err, ErrBlocked) {
				t.Fatalf("err = %v, want ErrBlocked", err)
			}
			var be *BlockedError
			if !errors.As(err, &be) || be.StatusCode != tt.status || be.Error() == "" {
				t.Errorf("BlockedError = %+v", be)
			}
			if calls.Load() != 1 || len(sl.waits) != 0 {
				t.Errorf("block must not be retried: calls=%d waits=%v", calls.Load(), sl.waits)
			}
		})
	}
}

func TestPlain403IsStatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(403)
		_, _ = w.Write([]byte("forbidden"))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv, nil)
	_, err := c.Get(context.Background(), "/", nil)
	var se *StatusError
	if errors.Is(err, ErrBlocked) || !errors.As(err, &se) || se.StatusCode != 403 {
		t.Fatalf("err = %v", err)
	}
}

func TestBodyTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", 100)))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv, func(o *Options) { o.MaxBodyBytes = 50 })
	_, err := c.Get(context.Background(), "/", nil)
	if !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestNetworkErrorRetried(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
	url := srv.URL
	srv.Close() // connection refused from now on
	sl := &sleeper{}
	c, err := New(Options{BaseURL: url, RPS: -1, Sleep: sl.Sleep, MaxRetries: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(context.Background(), "/", nil); err == nil {
		t.Fatal("want error")
	}
	if len(sl.waits) != 2 {
		t.Errorf("waits = %v, want 2 retries", sl.waits)
	}
}

func TestTimeoutRetried(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	defer close(release)
	c, _ := newTestClient(t, srv, func(o *Options) { o.Timeout = 50 * time.Millisecond })
	body, err := c.Get(context.Background(), "/", nil)
	if err != nil || string(body) != "ok" {
		t.Fatalf("body=%q err=%v", body, err)
	}
}

func TestContextCanceled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	c, _ := newTestClient(t, srv, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Get(ctx, "/", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestSleepErrorStopsRetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	boom := errors.New("boom")
	c, _ := newTestClient(t, srv, func(o *Options) {
		o.Sleep = func(context.Context, time.Duration) error { return boom }
	})
	if _, err := c.Get(context.Background(), "/", nil); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL, RPS: 20, Burst: 1})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for range 4 {
		if _, err := c.Get(context.Background(), "/", nil); err != nil {
			t.Fatal(err)
		}
	}
	// Burst 1 at 20 rps: requests 2..4 wait about 50 ms each.
	if el := time.Since(start); el < 120*time.Millisecond {
		t.Errorf("4 requests took %v, rate limiter did not slow them", el)
	}
}

func TestRewriteURL(t *testing.T) {
	c, err := New(Options{BaseURL: "http://127.0.0.1:9999/"})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ in, want string }{
		{"https://www.bigbang.rs/laptopovi/x-%28a%29-1?a=b", "http://127.0.0.1:9999/laptopovi/x-%28a%29-1?a=b"},
		{"https://bigbang.rs/search?q=a", "http://127.0.0.1:9999/search?q=a"},
		{"http://WWW.BIGBANG.RS/", "http://127.0.0.1:9999/"},
		{"https://example.com/x", "https://example.com/x"},
		{"/laptopovi", "/laptopovi"},
		{"::bad", "::bad"},
	}
	for _, tt := range tests {
		if got := c.RewriteURL(tt.in); got != tt.want {
			t.Errorf("RewriteURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if c.BaseURL() != "http://127.0.0.1:9999" {
		t.Errorf("BaseURL = %q", c.BaseURL())
	}
}

func TestNewErrorsAndDefaults(t *testing.T) {
	if _, err := New(Options{BaseURL: "not a url"}); err == nil {
		t.Error("want error for bad base URL")
	}
	c, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL() != DefaultBaseURL || c.maxRetries != DefaultMaxRetries || c.maxBody != DefaultMaxBodyBytes {
		t.Errorf("defaults not applied: %+v", c)
	}
	if c.http.Timeout != DefaultTimeout {
		t.Errorf("timeout = %v", c.http.Timeout)
	}
}

func TestSleepContext(t *testing.T) {
	if err := sleepContext(context.Background(), 0); err != nil {
		t.Error(err)
	}
	if err := sleepContext(context.Background(), time.Millisecond); err != nil {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepContext(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestResolveInvalidPath(t *testing.T) {
	c, _ := New(Options{})
	if _, err := c.Get(context.Background(), "http://[::1", nil); err == nil {
		t.Error("want error for invalid path")
	}
}

func TestWaitTimeBeyondBackoff(t *testing.T) {
	c, _ := New(Options{Backoff: []time.Duration{time.Second}})
	if got := c.waitTime(5, nil); got != time.Second {
		t.Errorf("waitTime = %v", got)
	}
}

func TestForeignHostRejected(t *testing.T) {
	c, _ := New(Options{BaseURL: "http://127.0.0.1:9"})
	for _, in := range []string{"https://example.com/x", "//example.com/x", "http://127.0.0.1:10/x"} {
		if _, err := c.Get(context.Background(), in, nil); !errors.Is(err, ErrForeignHost) {
			t.Errorf("Get(%q) err = %v, want ErrForeignHost", in, err)
		}
	}
}
