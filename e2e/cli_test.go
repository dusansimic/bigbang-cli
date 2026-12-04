//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type card struct {
	SKU   string `json:"sku"`
	Name  string `json:"name"`
	Price *struct {
		Amount int64 `json:"amount"`
	} `json:"price"`
}

type page struct {
	Source  string   `json:"source"`
	Total   *int     `json:"total"`
	Page    int      `json:"page"`
	Pages   int      `json:"pages"`
	HasMore bool     `json:"has_more"`
	Items   []card   `json:"items"`
	Hints   []string `json:"hints"`
}

type category struct {
	Slug     string     `json:"slug"`
	Children []category `json:"children"`
}

type errBody struct {
	Error struct {
		Code       string `json:"code"`
		Message    string `json:"message"`
		Candidates []any  `json:"candidates"`
	} `json:"error"`
}

// wantError checks the error JSON on stderr, the exit code and an empty stdout.
func wantError(t *testing.T, r result, code string, exit int) errBody {
	t.Helper()
	validate(t, "error", r.stderr)
	var e errBody
	decode(t, r.stderr, &e)
	if e.Error.Code != code || r.code != exit {
		t.Fatalf("code = %q exit = %d, want %q %d\n%s", e.Error.Code, r.code, code, exit, r.stderr)
	}
	if r.stdout != "" {
		t.Errorf("stdout is not empty on error:\n%.300s", r.stdout)
	}
	return e
}

func sorted(items []card, desc bool) bool {
	for i := 1; i < len(items); i++ {
		a, b := items[i-1].Price, items[i].Price
		if a == nil || b == nil {
			return false
		}
		if (!desc && a.Amount > b.Amount) || (desc && a.Amount < b.Amount) {
			return false
		}
	}
	return len(items) > 0
}

// skus returns two SKUs of products that exist on the site under test.
func skus(t *testing.T) (string, string) {
	t.Helper()
	if !live {
		return "358132", "333960"
	}
	r := bb(t, "search", "iphone", "--limit", "10").mustOK(t)
	var p page
	decode(t, r.stdout, &p)
	if len(p.Items) < 2 {
		t.Fatalf("live search for iphone gave %d items", len(p.Items))
	}
	return p.Items[0].SKU, p.Items[1].SKU
}

func TestVersion(t *testing.T) {
	r := bb(t, "version").mustOK(t)
	validate(t, "version", r.stdout)
}

func TestSearch(t *testing.T) {
	q := "laptop"
	if live {
		q = "iphone 17"
	}
	r := bb(t, "search", q).mustOK(t)
	validate(t, "result-page", r.stdout)
	var p page
	decode(t, r.stdout, &p)
	if p.Source != "search" || len(p.Items) == 0 || p.Page != 1 {
		t.Fatalf("page = %+v", p)
	}
	if !live && (len(p.Items) != 25 || p.Pages != 48 || !p.HasMore) {
		t.Errorf("items = %d pages = %d has_more = %v", len(p.Items), p.Pages, p.HasMore)
	}
	if !strings.HasPrefix(r.stdout, "{\n  \"") {
		t.Errorf("stdout is not indented JSON:\n%.80s", r.stdout)
	}
}

func TestSearchPagingAndLimit(t *testing.T) {
	if live {
		t.Skip("fixture pages")
	}
	r := bb(t, "search", "laptop", "--page", "48").mustOK(t)
	validate(t, "result-page", r.stdout)
	var p page
	decode(t, r.stdout, &p)
	if p.Page != 48 || p.HasMore {
		t.Errorf("last page = %+v", p)
	}
	r = bb(t, "search", "laptop", "--limit", "5").mustOK(t)
	decode(t, r.stdout, &p)
	if len(p.Items) != 5 {
		t.Errorf("items = %d, want 5", len(p.Items))
	}
}

func TestSearchFallbackHint(t *testing.T) {
	if live {
		t.Skip("fixture query")
	}
	r := bb(t, "search", "5070 rtx").mustOK(t)
	validate(t, "result-page", r.stdout)
	var p page
	decode(t, r.stdout, &p)
	if len(p.Items) == 0 || !slices.ContainsFunc(p.Hints, func(h string) bool { return strings.Contains(h, "reordered query") }) {
		t.Errorf("page = %+v", p)
	}
}

func TestCategories(t *testing.T) {
	r := bb(t, "categories").mustOK(t)
	validate(t, "categories", r.stdout)
	var res struct {
		Count      int        `json:"count"`
		Categories []category `json:"categories"`
	}
	decode(t, r.stdout, &res)
	min := 100
	if live {
		min = 300
	}
	if res.Count < min || !slices.ContainsFunc(res.Categories, func(c category) bool { return len(c.Children) > 0 }) {
		t.Errorf("count = %d", res.Count)
	}

	r = bb(t, "categories", "--find", "monitor").mustOK(t)
	validate(t, "categories", r.stdout)
	res.Categories = nil
	decode(t, r.stdout, &res)
	if len(res.Categories) == 0 || res.Categories[0].Slug != "monitori" {
		t.Errorf("find monitor = %+v", res.Categories)
	}

	r = bb(t, "categories", "--flat").mustOK(t)
	validate(t, "categories", r.stdout)
	res.Categories = nil
	decode(t, r.stdout, &res)
	if res.Count != len(res.Categories) {
		t.Errorf("flat count %d != %d", res.Count, len(res.Categories))
	}
	for _, c := range res.Categories {
		if len(c.Children) > 0 {
			t.Fatalf("flat entry %s has children", c.Slug)
		}
	}
}

func TestCategoriesText(t *testing.T) {
	r := bb(t, "categories", "--find", "monitor", "--format", "text").mustOK(t)
	if !strings.Contains(r.stdout, "monitori") {
		t.Errorf("text output:\n%s", r.stdout)
	}
}

func TestFacets(t *testing.T) {
	r := bb(t, "facets", "laptopovi").mustOK(t)
	validate(t, "facets", r.stdout)
	var f struct {
		Category struct{ Slug string } `json:"category"`
		PriceMin int                   `json:"price_min"`
		PriceMax int                   `json:"price_max"`
		Facets   []any                 `json:"facets"`
	}
	decode(t, r.stdout, &f)
	if f.Category.Slug != "laptopovi" || len(f.Facets) < 5 || f.PriceMax <= f.PriceMin {
		t.Errorf("facets = %+v", f)
	}
	r = bb(t, "facets", "laptopovi", "--format", "text").mustOK(t)
	if !strings.Contains(r.stdout, "(laptopovi)") || !strings.Contains(r.stdout, "price: ") {
		t.Errorf("text output:\n%.300s", r.stdout)
	}
}

func TestBrowse(t *testing.T) {
	r := bb(t, "browse", "laptopovi", "--sort", "price-asc").mustOK(t)
	validate(t, "result-page", r.stdout)
	var p page
	decode(t, r.stdout, &p)
	if p.Source != "browse" || p.Total == nil || *p.Total <= 0 || !sorted(p.Items, false) {
		t.Errorf("price-asc page: total=%v sorted=%v", p.Total, sorted(p.Items, false))
	}
	if !live && (len(p.Items) != 25 || *p.Total != 568) {
		t.Errorf("items = %d total = %d, want 25 and 568", len(p.Items), *p.Total)
	}
}

func TestBrowseFilter(t *testing.T) {
	r := bb(t, "browse", "laptopovi", "--filter", "Proizvodjač=ACER").mustOK(t)
	validate(t, "result-page", r.stdout)
	var p page
	decode(t, r.stdout, &p)
	if p.Total == nil || *p.Total <= 0 || len(p.Items) == 0 {
		t.Fatalf("page = %+v", p)
	}
	for _, it := range p.Items {
		if !strings.Contains(strings.ToLower(it.Name), "acer") {
			t.Errorf("item is not an Acer: %s", it.Name)
		}
	}
}

func TestBrowsePage2(t *testing.T) {
	if live {
		t.Skip("fixture page")
	}
	r := bb(t, "browse", "laptopovi", "--page", "2").mustOK(t)
	validate(t, "result-page", r.stdout)
	var p page
	decode(t, r.stdout, &p)
	if p.Page != 2 || len(p.Items) == 0 {
		t.Errorf("page = %+v", p)
	}
}

func TestBrowsePriceRange(t *testing.T) {
	// Live-only: the fakesite has fixtures only for fixed requests.
	if !live {
		t.Skip("no fixture for a price range")
	}
	r := bb(t, "browse", "monitori", "--min-price", "20000", "--max-price", "40000", "--sort", "price-desc").mustOK(t)
	validate(t, "result-page", r.stdout)
	var p page
	decode(t, r.stdout, &p)
	if !sorted(p.Items, true) {
		t.Error("prices are not sorted descending")
	}
	for _, it := range p.Items {
		if a := it.Price.Amount; a < 20000_00 || a > 40000_00 {
			t.Errorf("price %d para outside the range", a)
		}
	}
}

func TestProduct(t *testing.T) {
	sku, _ := skus(t)
	r := bb(t, "product", sku).mustOK(t)
	validate(t, "product", r.stdout)
	var p struct {
		SKU   string `json:"sku"`
		Price *struct {
			Amount int64 `json:"amount"`
		} `json:"price"`
		Specs []any `json:"specs"`
	}
	decode(t, r.stdout, &p)
	if p.SKU != sku || p.Price == nil || p.Price.Amount <= 0 || len(p.Specs) == 0 {
		t.Errorf("product = %+v", p)
	}

	r = bb(t, "product", sku, "--no-price").mustOK(t)
	validate(t, "product", r.stdout)
	decode(t, r.stdout, &p)
	if p.Price != nil {
		t.Errorf("--no-price gave a price: %+v", p.Price)
	}

	r = bb(t, "product", sku, "--format", "text").mustOK(t)
	if !strings.Contains(r.stdout, sku) {
		t.Errorf("text output:\n%.300s", r.stdout)
	}
}

type cmpRow struct {
	Differs bool `json:"differs"`
}

func TestCompare(t *testing.T) {
	a, b := skus(t)
	r := bb(t, "compare", a, b).mustOK(t)
	validate(t, "compare", r.stdout)
	var c struct {
		Products []any    `json:"products"`
		Rows     []cmpRow `json:"rows"`
	}
	decode(t, r.stdout, &c)
	if len(c.Products) != 2 || len(c.Rows) == 0 {
		t.Fatalf("compare = %+v", c)
	}
	if !slices.ContainsFunc(c.Rows, func(r cmpRow) bool { return r.Differs }) {
		t.Error("no row differs")
	}
	r = bb(t, "compare", a, b, "--format", "text").mustOK(t)
	if !strings.Contains(r.stdout, "* = values differ") {
		t.Errorf("text output:\n%.300s", r.stdout)
	}
}

func TestGoldenText(t *testing.T) {
	if live {
		t.Skip("golden files need fixed data")
	}
	cases := []struct {
		file string
		args []string
	}{
		{"search-laptop.txt", []string{"search", "laptop", "--format", "text"}},
		{"browse-laptopovi.txt", []string{"browse", "laptopovi", "--sort", "price-asc", "--format", "text"}},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			got := bb(t, tc.args...).mustOK(t).stdout
			path := filepath.Join("testdata", tc.file)
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil { //nolint:gosec // test data
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run with -update to create it)", err)
			}
			if got != string(want) {
				t.Errorf("output differs from %s (run with -update to accept):\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
			}
		})
	}
}

func TestTextTable(t *testing.T) {
	// Live-safe shape check of the text table.
	r := bb(t, "browse", "laptopovi", "--format", "text").mustOK(t)
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if len(lines) < 3 || !strings.HasPrefix(lines[0], "SKU") || !strings.Contains(lines[0], "BADGES") {
		t.Fatalf("text output:\n%.400s", r.stdout)
	}
	if !strings.Contains(r.stdout, " RSD") || !strings.Contains(r.stdout, "total ") {
		t.Errorf("no price or total in:\n%.400s", r.stdout)
	}
	for _, l := range lines[1 : len(lines)-1] {
		if strings.HasPrefix(l, "hint:") {
			continue
		}
		if f := strings.Fields(l); len(f) > 0 && len([]rune(l)) > 200 {
			t.Errorf("line too long (%d runes): %.100s", len([]rune(l)), l)
		}
	}
}

func TestErrorNotFound(t *testing.T) {
	r := bb(t, "browse", "no-such-category-zzz")
	wantError(t, r, "not_found", 1)
	r = bb(t, "facets", "no-such-category-zzz", "--format", "text")
	wantError(t, r, "not_found", 1)
}

func TestErrorAmbiguous(t *testing.T) {
	r := bb(t, "facets", "oprema")
	e := wantError(t, r, "ambiguous", 1)
	if len(e.Error.Candidates) < 2 {
		t.Errorf("candidates = %v", e.Error.Candidates)
	}
}

func TestErrorGroupCategory(t *testing.T) {
	r := bb(t, "browse", "laptopovi-i-tableti")
	e := wantError(t, r, "group_category", 1)
	var slugs []string
	for _, c := range e.Error.Candidates {
		if m, ok := c.(map[string]any); ok {
			slugs = append(slugs, m["slug"].(string))
		}
	}
	if !slices.Contains(slugs, "laptopovi") || !slices.Contains(slugs, "tableti") {
		t.Errorf("children = %v", slugs)
	}
}

func TestErrorInvalidInput(t *testing.T) {
	for _, args := range [][]string{
		{"browse", "laptopovi", "--sort", "cheapest"},
		{"compare", "358132"},
		{"search"},
		{"search", "x", "--limit", "many"},
		{"nonsense"},
		{"--format", "xml", "version"},
	} {
		wantError(t, bb(t, args...), "invalid_input", 1)
	}
}

func TestErrorBlocked(t *testing.T) {
	url := startFake(t, "challenge")
	r := bbWith(t, url, filepath.Join(t.TempDir(), "cache"), "search", "laptop")
	wantError(t, r, "blocked", 2)
}

func TestErrorTextModeStillJSON(t *testing.T) {
	r := bb(t, "browse", "no-such-category-zzz", "--format", "text")
	wantError(t, r, "not_found", 1)
}

func TestCacheHit(t *testing.T) {
	url := startFake(t, "")
	dir := filepath.Join(t.TempDir(), "cache")
	bbWith(t, url, dir, "facets", "laptopovi").mustOK(t)
	first := fakeStats(t, url)
	if first["/laptopovi"] != 1 || first["/"] != 1 {
		t.Fatalf("requests after the first call = %v", first)
	}
	bbWith(t, url, dir, "facets", "laptopovi").mustOK(t)
	second := fakeStats(t, url)
	if second["/laptopovi"] != 1 || second["/"] != 1 {
		t.Errorf("second call hit the site: before %v, after %v", first, second)
	}

	// --no-cache goes to the site again.
	bbWith(t, url, dir, "facets", "laptopovi", "--no-cache").mustOK(t)
	third := fakeStats(t, url)
	if third["/laptopovi"] != 2 {
		t.Errorf("--no-cache did not hit the site: %v", third)
	}

	// cache clear removes the data.
	bbWith(t, url, dir, "cache", "clear").mustOK(t)
	bbWith(t, url, dir, "facets", "laptopovi").mustOK(t)
	if fourth := fakeStats(t, url); fourth["/laptopovi"] != 3 {
		t.Errorf("facets after cache clear: %v", fourth)
	}
}

func TestCacheCommands(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	r := bbWith(t, fakeURL, dir, "cache", "path").mustOK(t)
	if strings.TrimSpace(r.stdout) != dir {
		t.Errorf("cache path = %q, want %q", r.stdout, dir)
	}
	if live {
		t.Skip("refresh and clear on the live site are covered by the other tests")
	}
	r = bbWith(t, fakeURL, dir, "cache", "refresh").mustOK(t)
	var res map[string]any
	decode(t, r.stdout, &res)
	if res["refreshed"] != true || res["path"] != dir {
		t.Errorf("refresh = %v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "categories.json")); err != nil {
		t.Errorf("tree cache file: %v", err)
	}
	r = bbWith(t, fakeURL, dir, "cache", "clear").mustOK(t)
	decode(t, r.stdout, &res)
	if res["cleared"] != true {
		t.Errorf("clear = %v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "categories.json")); !os.IsNotExist(err) {
		t.Errorf("tree cache file still there: %v", err)
	}
}

func TestSkillInstall(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "skill")
	r := bb(t, "skill", "install", "--dir", dir)
	if r.code != 0 {
		t.Fatalf("code %d: %s", r.code, r.stderr)
	}
	var out struct {
		Path string `json:"path"`
	}
	decode(t, r.stdout, &out)
	if out.Path != filepath.Join(dir, "SKILL.md") {
		t.Fatalf("path = %q", out.Path)
	}
	data, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	front, body, ok := strings.Cut(strings.TrimPrefix(string(data), "---\n"), "\n---\n")
	if !ok {
		t.Fatalf("no frontmatter:\n%.300s", data)
	}
	var fm struct {
		Name         string `yaml:"name"`
		Description  string `yaml:"description"`
		ArgumentHint string `yaml:"argument-hint"`
		AllowedTools string `yaml:"allowed-tools"`
	}
	if err := yaml.Unmarshal([]byte(front), &fm); err != nil {
		t.Fatalf("frontmatter is not YAML: %v\n%s", err, front)
	}
	if fm.Name != "bigbang" || fm.AllowedTools != "Bash(bigbang *)" || fm.ArgumentHint == "" || !strings.Contains(fm.Description, "bigbang.rs") {
		t.Errorf("frontmatter = %+v", fm)
	}
	if !strings.Contains(body, "$ARGUMENTS") {
		t.Error("body lost $ARGUMENTS")
	}

	wantError(t, bb(t, "skill", "install", "--dir", dir), "invalid_input", 1)
	if r := bb(t, "skill", "install", "--dir", dir, "--force"); r.code != 0 {
		t.Errorf("--force: code %d: %s", r.code, r.stderr)
	}
}
