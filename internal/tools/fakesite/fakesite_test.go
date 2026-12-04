package fakesite

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// reply is the part of a response the tests look at.
type reply struct {
	StatusCode int
	Header     http.Header
}

func get(t *testing.T, s *Server, path string, header map[string]string) (reply, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, s.URL()+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply{StatusCode: resp.StatusCode, Header: resp.Header}, string(body)
}

func ajaxPath(filters, sortBy, paged string) string {
	v := url.Values{"display": {"list"}, "filters": {filters}, "paged": {paged}, "sort_by": {sortBy}}
	return "/ajax-filter?" + v.Encode()
}

const (
	product1Path = "/laptopovi/asus-vivobook-15-x1504va_bqa4105-%28full-hd-ips.-core-5-120u.-16gb.-512gb-ssd%29-358132"
	filtersLap   = "cid=2&ctype=c&price_from=0&price_to=99999999"
)

func TestRoutingPages(t *testing.T) {
	s := NewT(t, Options{})
	tests := []struct {
		name   string
		path   string
		status int
		want   string // substring of the body
	}{
		{"home", "/", 200, "categoriesMegaMenu"},
		{"category", "/laptopovi", 200, `id="cid"`},
		{"category trailing slash", "/laptopovi/", 200, `id="cid"`},
		{"group", "/laptopovi-i-tableti", 200, "Prikaži sve"},
		{"product encoded parens", product1Path, 200, "SKU: 358132"},
		{"product literal parens", "/laptopovi/asus-vivobook-15-x1504va_bqa4105-(full-hd-ips.-core-5-120u.-16gb.-512gb-ssd)-358132", 200, "SKU: 358132"},
		{"unknown path", "/nema-takve-kategorije", 404, ""},
		{"unknown product", "/laptopovi/nepostojeci-1", 404, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := get(t, s, tt.path, nil)
			if resp.StatusCode != tt.status || !strings.Contains(body, tt.want) {
				t.Errorf("status = %d, contains %q = %v", resp.StatusCode, tt.want, strings.Contains(body, tt.want))
			}
		})
	}
}

func TestRoutingSearch(t *testing.T) {
	s := NewT(t, Options{})
	tests := []struct {
		name string
		path string
		want string
		not  string
	}{
		{"laptop page 1", "/search?q=laptop", `title="Poslednja strana"`, ""},
		{"laptop explicit page 1", "/search?q=laptop&page=1", `title="Poslednja strana"`, ""},
		{"laptop last page", "/search?q=laptop&page=48", `<span class="current-page">48</span>`, ""},
		{"spaces and case", "/search?q=++RTX++5070+", "5070", "nije pronadjen nijedan artikl"},
		{"cyrillic", "/search?q=" + url.QueryEscape("лаптоп"), `title="Poslednja strana"`, ""},
		{"sku", "/search?q=358132", "358132", "nije pronadjen nijedan artikl"},
		{"unknown search gives zero page", "/search?q=nesto+sasvim+drugo", "nije pronadjen nijedan artikl", ""},
		{"known zero fixture", "/search?q=5070+rtx", "nije pronadjen nijedan artikl", ""},
		{"unknown page of known query", "/search?q=laptop&page=7", "nije pronadjen nijedan artikl", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := get(t, s, tt.path, nil)
			if resp.StatusCode != 200 || !strings.Contains(body, tt.want) {
				t.Errorf("status = %d, missing %q", resp.StatusCode, tt.want)
			}
			if tt.not != "" && strings.Contains(body, tt.not) {
				t.Errorf("body contains %q", tt.not)
			}
		})
	}
}

type ajaxBody struct {
	Total string `json:"total"`
	HTML  string `json:"html"`
}

func TestRoutingAjaxFilter(t *testing.T) {
	s := NewT(t, Options{})
	tests := []struct {
		name  string
		path  string
		total string
	}{
		{"default", ajaxPath(filtersLap, "default", "1"), "568"},
		{"missing sort and page default", "/ajax-filter?filters=" + url.QueryEscape(filtersLap), "568"},
		{"filters in other order", ajaxPath("price_to=99999999&price_from=0&ctype=c&cid=2", "default", "1"), "568"},
		{"page 2", ajaxPath(filtersLap, "default", "2"), "568"},
		{"price asc", ajaxPath(filtersLap, "priceAsc", "1"), "568"},
		{"brand 4", ajaxPath(filtersLap+"&prod[]=4", "default", "1"), "46"},
		{"brand 4 encoded brackets", ajaxPath(filtersLap+"&prod%5B%5D=4", "default", "1"), "46"},
		{"monitori", ajaxPath("cid=22&ctype=c&price_from=0&price_to=99999999", "default", "1"), "530"},
		{"zero fixture", ajaxPath("cid=2&ctype=c&price_from=1&price_to=2", "default", "1"), "0"},
		{"unknown filters", ajaxPath(filtersLap+"&prod[]=999999", "default", "1"), "0"},
		{"unknown sort", ajaxPath(filtersLap, "name", "1"), "0"},
		{"bad filters string", "/ajax-filter?filters=%zz", "0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := get(t, s, tt.path, nil)
			if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
				t.Fatalf("status = %d, type = %q", resp.StatusCode, resp.Header.Get("Content-Type"))
			}
			var got ajaxBody
			if err := json.Unmarshal([]byte(body), &got); err != nil {
				t.Fatalf("invalid json: %v", err)
			}
			if got.Total != tt.total {
				t.Errorf("total = %q, want %q", got.Total, tt.total)
			}
		})
	}

	// Zero results of an unknown filter have the shape the parser expects.
	_, body := get(t, s, ajaxPath(filtersLap+"&prod[]=999999", "default", "1"), nil)
	if body != zeroAjaxBody {
		t.Errorf("zero body = %s", body)
	}
	// Page 2 differs from page 1.
	_, p1 := get(t, s, ajaxPath(filtersLap, "default", "1"), nil)
	_, p2 := get(t, s, ajaxPath(filtersLap, "default", "2"), nil)
	if p1 == p2 {
		t.Error("page 1 and page 2 are equal")
	}
}

func TestBodyRewrite(t *testing.T) {
	s := NewT(t, Options{})
	for _, path := range []string{"/", "/search?q=laptop", product1Path} {
		_, body := get(t, s, path, nil)
		if strings.Contains(body, "https://www.bigbang.rs") || strings.Contains(body, "http://www.bigbang.rs") {
			t.Errorf("%s: body still has the real host", path)
		}
		if !strings.Contains(body, s.URL()) {
			t.Errorf("%s: body has no URL of the fake site", path)
		}
	}
	_, body := get(t, s, ajaxPath(filtersLap, "default", "1"), nil)
	if strings.Contains(body, `https:\/\/www.bigbang.rs`) {
		t.Error("ajax json still has the escaped real host")
	}
	var got ajaxBody
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("rewritten json is invalid: %v", err)
	}
	if !strings.Contains(got.HTML, s.URL()+"/laptopovi/") {
		t.Error("json html has no rewritten product URL")
	}
}

func TestStats(t *testing.T) {
	s := NewT(t, Options{})
	get(t, s, "/search?q=laptop", nil)
	get(t, s, "/search?q=laptop&page=2", nil)
	get(t, s, "/laptopovi", nil)
	get(t, s, "/nema", nil)

	resp, body := get(t, s, "/_stats", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var st Stats
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		t.Fatal(err)
	}
	if st.Total != 4 || st.Paths["/search"] != 2 || st.Paths["/laptopovi"] != 1 || st.Paths["/nema"] != 1 {
		t.Errorf("stats = %+v", st)
	}
	if _, ok := st.Paths["/_stats"]; ok {
		t.Error("/_stats must not count itself")
	}
	if got := s.Stats(); got.Total != 4 {
		t.Errorf("Stats() = %+v", got)
	}
	s.ResetStats()
	if got := s.Stats(); got.Total != 0 {
		t.Errorf("after reset: %+v", got)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	s := NewT(t, Options{})
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, s.URL()+"/search?q=laptop", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d", resp.StatusCode)
	}
}

func TestFault429Once(t *testing.T) {
	s := NewT(t, Options{})
	h := map[string]string{FaultHeader: Fault429Once}
	resp, _ := get(t, s, "/laptopovi", h)
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
		t.Errorf("first: status = %d, Retry-After = %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	resp, body := get(t, s, "/laptopovi", h)
	if resp.StatusCode != 200 || !strings.Contains(body, `id="cid"`) {
		t.Errorf("second: status = %d", resp.StatusCode)
	}
	// Another path has its own first failure.
	resp, _ = get(t, s, "/monitori", h)
	if resp.StatusCode != 429 {
		t.Errorf("other path first: status = %d", resp.StatusCode)
	}
	// Without the header there is no fault.
	resp, _ = get(t, s, "/monitori2", nil)
	if resp.StatusCode != 404 {
		t.Errorf("no header: status = %d", resp.StatusCode)
	}
}

func TestFault503(t *testing.T) {
	s := NewT(t, Options{})
	for range 3 {
		resp, _ := get(t, s, "/", map[string]string{FaultHeader: Fault503})
		if resp.StatusCode != 503 {
			t.Fatalf("status = %d", resp.StatusCode)
		}
	}
}

func TestFaultChallenge(t *testing.T) {
	s := NewT(t, Options{})
	resp, body := get(t, s, "/", map[string]string{FaultHeader: FaultChallenge})
	if resp.StatusCode != 403 || resp.Header.Get("Cf-Mitigated") != "challenge" ||
		!strings.Contains(body, "Just a moment") {
		t.Errorf("status = %d, header = %q", resp.StatusCode, resp.Header.Get("Cf-Mitigated"))
	}
}

func TestFaultSlow(t *testing.T) {
	s := NewT(t, Options{SlowDelay: 150 * time.Millisecond})
	start := time.Now()
	resp, _ := get(t, s, "/laptopovi", map[string]string{FaultHeader: FaultSlow})
	if resp.StatusCode != 200 {
		t.Errorf("status = %d", resp.StatusCode)
	}
	if el := time.Since(start); el < 140*time.Millisecond {
		t.Errorf("slow fault answered after %v", el)
	}
}

func TestOptionFault(t *testing.T) {
	s := NewT(t, Options{Fault: Fault503})
	if resp, _ := get(t, s, "/", nil); resp.StatusCode != 503 {
		t.Errorf("option fault: status = %d", resp.StatusCode)
	}
	// The stats endpoint is never faulted.
	if resp, _ := get(t, s, "/_stats", nil); resp.StatusCode != 200 {
		t.Errorf("stats status = %d", resp.StatusCode)
	}
	// A request header overrides the default fault.
	if resp, _ := get(t, s, "/", map[string]string{FaultHeader: "none"}); resp.StatusCode != 200 {
		t.Errorf("header override: status = %d", resp.StatusCode)
	}
}

func TestEnvFault(t *testing.T) {
	t.Setenv(EnvFault, FaultChallenge)
	s := NewT(t, Options{})
	if resp, _ := get(t, s, "/", nil); resp.StatusCode != 403 {
		t.Errorf("env fault: status = %d", resp.StatusCode)
	}
}

func TestFixtureDirResolution(t *testing.T) {
	// Explicit option.
	dir, err := filepath.Abs("../../../testdata/fixtures")
	if err != nil {
		t.Fatal(err)
	}
	s := NewT(t, Options{FixturesDir: dir})
	if resp, _ := get(t, s, "/", nil); resp.StatusCode != 200 {
		t.Errorf("explicit dir: status = %d", resp.StatusCode)
	}
	// Environment variable.
	t.Setenv(EnvFixtures, dir)
	s2 := NewT(t, Options{})
	if resp, _ := get(t, s2, "/", nil); resp.StatusCode != 200 {
		t.Errorf("env dir: status = %d", resp.StatusCode)
	}
	// Bad directory.
	if _, err := New(Options{FixturesDir: t.TempDir()}); err == nil {
		t.Error("want error for a directory without manifest")
	}
}

func TestNotFoundWalkingUp(t *testing.T) {
	t.Setenv(EnvFixtures, "")
	t.Chdir(t.TempDir())
	if _, err := New(Options{}); err == nil {
		t.Error("want error when no fixtures are found")
	}
}

func TestBrokenManifestAndFixture(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json", "not json")
	if _, err := New(Options{FixturesDir: dir}); err == nil {
		t.Error("want error for bad manifest")
	}
	write("manifest.json", `[{"name":"a","file":"missing.html","path":"/a"}]`)
	if _, err := New(Options{FixturesDir: dir}); err == nil {
		t.Error("want error for missing fixture file")
	}
	write("a.html", "<html>a</html>")
	write("manifest.json", `[{"name":"a","file":"a.html","path":"/a/"}]`)
	s := NewT(t, Options{FixturesDir: dir})
	resp, body := get(t, s, "/a", nil)
	if resp.StatusCode != 200 || body != "<html>a</html>" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		t.Errorf("status = %d body = %q type = %q", resp.StatusCode, body, resp.Header.Get("Content-Type"))
	}
	// Without a search-zero fixture the server still has a zero page.
	_, body = get(t, s, "/search?q=x", nil)
	if !strings.Contains(body, "nije pronadjen nijedan artikl") {
		t.Errorf("zero page = %q", body)
	}
	write("manifest.json", `[{"name":"b","file":"a.html","path":"/ajax-filter","query":{"filters":["a=%zz"]}}]`)
	if _, err := New(Options{FixturesDir: dir}); err == nil {
		t.Error("want error for bad filters in manifest")
	}
}

func TestListenError(t *testing.T) {
	if _, err := New(Options{Addr: "256.0.0.1:99999"}); err == nil {
		t.Error("want listen error")
	}
}
