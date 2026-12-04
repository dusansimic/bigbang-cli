// Package fakesite replays the saved fixtures of testdata/fixtures as a local
// HTTP server. Tests and the e2e suite use it instead of the real site.
package fakesite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dusansimic/bigbang-cli/internal/textnorm"
)

// Fault names.
const (
	FaultNone      = ""
	Fault429Once   = "429-once"
	Fault503       = "503"
	FaultChallenge = "challenge"
	FaultSlow      = "slow"

	// FaultHeader is the request header that sets a fault for one request.
	FaultHeader = "X-Fakesite-Fault"
	// EnvFault and EnvFixtures are the environment variables read by New.
	EnvFault    = "FAKESITE_FAULT"
	EnvFixtures = "FAKESITE_FIXTURES"

	// DefaultSlowDelay is longer than the default client timeout (20 s).
	DefaultSlowDelay = 25 * time.Second

	zeroSearchName = "search-zero"
	zeroAjaxBody   = `{"args":{},"total":"0","html":"<div id=\"filtersinfo\">Nisu pronadjeni proizvodi</div>","pagination_html":""}`
	statsPath      = "/_stats"
)

// Options configure a Server.
type Options struct {
	// FixturesDir is the fixture directory. Empty: env FAKESITE_FIXTURES, then
	// the first testdata/fixtures found walking up from the working directory.
	FixturesDir string
	// Addr is the listen address. Empty = "127.0.0.1:0".
	Addr string
	// Fault is the default fault for all requests. Empty: env FAKESITE_FAULT.
	Fault string
	// SlowDelay is the sleep of the "slow" fault. Zero = DefaultSlowDelay.
	SlowDelay time.Duration
}

type manifestEntry struct {
	Name        string              `json:"name"`
	File        string              `json:"file"`
	Path        string              `json:"path"`
	Query       map[string][]string `json:"query"`
	ContentType string              `json:"content_type"`
}

type fixture struct {
	body        []byte
	contentType string
}

// Server is a running fake site.
type Server struct {
	ln        net.Listener
	srv       *http.Server
	url       string
	slowDelay time.Duration
	defFault  string

	pages  map[string]fixture // decoded path -> page
	search map[string]fixture // normalized q + "|" + page
	ajax   map[string]fixture // canonical filters + sort + page
	zero   fixture

	mu       sync.Mutex
	counts   map[string]int
	faulted  map[string]bool // paths that had their 429-once
	bodyHost []replacer
}

type replacer struct{ from, to string }

// Stats is the JSON of GET /_stats.
type Stats struct {
	Total int            `json:"total"`
	Paths map[string]int `json:"paths"`
}

// New loads the fixtures and starts the server.
func New(opts Options) (*Server, error) {
	dir, err := findFixtures(opts.FixturesDir)
	if err != nil {
		return nil, err
	}
	s := &Server{
		pages:     map[string]fixture{},
		search:    map[string]fixture{},
		ajax:      map[string]fixture{},
		counts:    map[string]int{},
		faulted:   map[string]bool{},
		slowDelay: opts.SlowDelay,
		defFault:  opts.Fault,
	}
	if s.slowDelay <= 0 {
		s.slowDelay = DefaultSlowDelay
	}
	if s.defFault == "" {
		s.defFault = os.Getenv(EnvFault)
	}
	if err := s.load(dir); err != nil {
		return nil, err
	}

	addr := opts.Addr
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("fakesite: listen on %s: %w", addr, err)
	}
	s.ln = ln
	s.url = "http://" + ln.Addr().String()
	s.bodyHost = bodyReplacers(s.url)
	s.srv = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.srv.Serve(ln) }()
	return s, nil
}

// TB is the part of testing.TB used by NewT.
type TB interface {
	Helper()
	Fatalf(format string, args ...any)
	Cleanup(func())
}

// NewT starts a server for a test and closes it at the end of the test.
func NewT(t TB, opts Options) *Server {
	t.Helper()
	s, err := New(opts)
	if err != nil {
		t.Fatalf("fakesite: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

// URL returns the base URL, for example "http://127.0.0.1:41233".
func (s *Server) URL() string { return s.url }

// Close stops the server and waits for requests that run.
func (s *Server) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.srv.Shutdown(ctx); err != nil {
		_ = s.srv.Close()
	}
}

// Stats returns the number of requests per path since the start. Requests to
// /_stats are not counted.
func (s *Server) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Stats{Paths: make(map[string]int, len(s.counts))}
	for p, n := range s.counts {
		st.Paths[p] = n
		st.Total += n
	}
	return st
}

// ResetStats sets all counters to zero and forgets the 429-once state.
func (s *Server) ResetStats() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counts = map[string]int{}
	s.faulted = map[string]bool{}
}

func findFixtures(explicit string) (string, error) {
	candidates := []string{explicit, os.Getenv(EnvFixtures)}
	for _, c := range candidates {
		if c != "" {
			if _, err := os.Stat(filepath.Join(c, "manifest.json")); err != nil {
				return "", fmt.Errorf("fakesite: no manifest.json in %q: %w", c, err)
			}
			return c, nil
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("fakesite: working directory: %w", err)
	}
	for {
		c := filepath.Join(dir, "testdata", "fixtures")
		if _, err := os.Stat(filepath.Join(c, "manifest.json")); err == nil {
			return c, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("fakesite: testdata/fixtures not found (set FakesiteOptions.FixturesDir or FAKESITE_FIXTURES)")
		}
		dir = parent
	}
}

func (s *Server) load(dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return fmt.Errorf("fakesite: read manifest: %w", err)
	}
	var entries []manifestEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("fakesite: parse manifest: %w", err)
	}
	for _, e := range entries {
		body, err := os.ReadFile(filepath.Join(dir, e.File))
		if err != nil {
			return fmt.Errorf("fakesite: read fixture %q: %w", e.Name, err)
		}
		fx := fixture{body: body, contentType: e.ContentType}
		if fx.contentType == "" {
			fx.contentType = "text/html; charset=UTF-8"
		}
		switch e.Path {
		case "/search":
			key := searchKey(first(e.Query["q"]), first(e.Query["page"]))
			setOnce(s.search, key, fx)
			if e.Name == zeroSearchName {
				s.zero = fx
			}
		case "/ajax-filter":
			key, err := ajaxKey(first(e.Query["filters"]), first(e.Query["sort_by"]), first(e.Query["paged"]))
			if err != nil {
				return fmt.Errorf("fakesite: fixture %q: %w", e.Name, err)
			}
			setOnce(s.ajax, key, fx)
		default:
			setOnce(s.pages, cleanPath(e.Path), fx)
		}
	}
	if s.zero.body == nil {
		s.zero = fixture{
			body:        []byte(`<html><body><div id="products"><center>Za termin koji ste uneli nije pronadjen nijedan artikl</center></div></body></html>`),
			contentType: "text/html; charset=UTF-8",
		}
	}
	return nil
}

func setOnce(m map[string]fixture, key string, fx fixture) {
	if _, ok := m[key]; !ok {
		m[key] = fx
	}
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func cleanPath(p string) string {
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	if p == "" {
		return "/"
	}
	return p
}

func searchKey(q, page string) string {
	n, err := strconv.Atoi(page)
	if err != nil || n < 1 {
		n = 1
	}
	// The real search ignores case, so the key is lower case.
	return strings.ToLower(textnorm.NormalizeQuery(q)) + "|" + strconv.Itoa(n)
}

// ajaxKey builds a key from the decoded "filters" form values (order of
// parameters and of values does not matter), sort_by and paged.
func ajaxKey(filters, sortBy, paged string) (string, error) {
	vals, err := url.ParseQuery(filters)
	if err != nil {
		return "", fmt.Errorf("bad filters %q: %w", filters, err)
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		vs := slices.Clone(vals[k])
		slices.Sort(vs)
		b.WriteString(k + "=" + strings.Join(vs, ",") + ";")
	}
	if sortBy == "" {
		sortBy = "default"
	}
	n, err := strconv.Atoi(paged)
	if err != nil || n < 1 {
		n = 1
	}
	return b.String() + "|" + sortBy + "|" + strconv.Itoa(n), nil
}

func bodyReplacers(own string) []replacer {
	escape := func(s string) string { return strings.ReplaceAll(s, "/", `\/`) }
	var rs []replacer
	for _, host := range []string{"www.bigbang.rs", "bigbang.rs"} {
		for _, scheme := range []string{"https", "http"} {
			from := scheme + "://" + host
			rs = append(rs, replacer{from, own}, replacer{escape(from), escape(own)})
		}
	}
	return rs
}

func (s *Server) rewrite(body []byte) []byte {
	out := string(body)
	for _, r := range s.bodyHost {
		out = strings.ReplaceAll(out, r.from, r.to)
	}
	return []byte(out)
}

// Handler returns the HTTP handler of the server.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(s.serve)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == statsPath {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s.Stats())
		return
	}
	path := cleanPath(r.URL.Path)
	s.mu.Lock()
	s.counts[path]++
	s.mu.Unlock()

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.applyFault(w, r, path) {
		return
	}

	fx, ok := s.route(r, path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", fx.contentType)
	_, _ = w.Write(s.rewrite(fx.body))
}

func (s *Server) route(r *http.Request, path string) (fixture, bool) {
	q := r.URL.Query()
	switch path {
	case "/search":
		if fx, ok := s.search[searchKey(q.Get("q"), q.Get("page"))]; ok {
			return fx, true
		}
		return s.zero, true
	case "/ajax-filter":
		key, err := ajaxKey(q.Get("filters"), q.Get("sort_by"), q.Get("paged"))
		if err == nil {
			if fx, ok := s.ajax[key]; ok {
				return fx, true
			}
		}
		return fixture{body: []byte(zeroAjaxBody), contentType: "application/json"}, true
	}
	fx, ok := s.pages[path]
	return fx, ok
}

// applyFault writes a fault response and returns true when it did.
func (s *Server) applyFault(w http.ResponseWriter, r *http.Request, path string) bool {
	fault := r.Header.Get(FaultHeader)
	if fault == "" {
		fault = s.defFault
	}
	switch fault {
	case Fault429Once:
		s.mu.Lock()
		done := s.faulted[path]
		s.faulted[path] = true
		s.mu.Unlock()
		if done {
			return false
		}
		w.Header().Set("Retry-After", "1")
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return true
	case Fault503:
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return true
	case FaultChallenge:
		w.Header().Set("Cf-Mitigated", "challenge")
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><head><title>Just a moment...</title></head><body><script>window._cf_chl_opt={};</script>cf-chl</body></html>`))
		return true
	case FaultSlow:
		select {
		case <-time.After(s.slowDelay):
		case <-r.Context().Done():
			return true
		}
		return false
	}
	return false
}
