package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/service"
	"github.com/dusansimic/bigbang-cli/internal/tools/fakesite"
)

// runCLI runs bigbang against a fakesite with a fresh cache directory.
func runCLI(t *testing.T, fake *fakesite.Server, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	return runCLIContext(t, context.Background(), fake, args...)
}

func runCLIContext(t *testing.T, ctx context.Context, fake *fakesite.Server, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	t.Setenv("BIGBANG_BASE_URL", "")
	t.Setenv("BIGBANG_RPS", "")
	t.Setenv("BIGBANG_CACHE_DIR", "")
	full := append([]string{"--base-url", fake.URL(), "--rps=-1", "--cache-dir", cacheDir(t)}, args...)
	var out, errb bytes.Buffer
	code = Run(ctx, full, &out, &errb)
	return out.String(), errb.String(), code
}

var cacheDirs = map[*testing.T]string{}

func cacheDir(t *testing.T) string {
	if d, ok := cacheDirs[t]; ok {
		return d
	}
	d := filepath.Join(t.TempDir(), "cache")
	cacheDirs[t] = d
	t.Cleanup(func() { delete(cacheDirs, t) })
	return d
}

func decode[T any](t *testing.T, s string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, s)
	}
	return v
}

func wantError(t *testing.T, stderr string, code int, wantCode string, wantExit int) service.Error {
	t.Helper()
	body := decode[struct {
		Error service.Error `json:"error"`
	}](t, stderr)
	if body.Error.Code != wantCode || code != wantExit {
		t.Fatalf("code = %q exit = %d, want %q %d\n%s", body.Error.Code, code, wantCode, wantExit, stderr)
	}
	return body.Error
}

func TestSearchJSON(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	out, errs, code := runCLI(t, fake, "search", "laptop")
	if code != 0 || errs != "" {
		t.Fatalf("exit %d: %s", code, errs)
	}
	page := decode[model.ResultPage](t, out)
	if page.Source != "search" || len(page.Items) != 25 || page.Pages != 48 {
		t.Errorf("page = %+v", page)
	}
	if !strings.HasPrefix(out, "{\n  \"source\"") {
		t.Errorf("output is not indented:\n%.80s", out)
	}
}

func TestSearchJoinsWordsAndFlags(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	out, _, code := runCLI(t, fake, "search", "rtx", "5070", "--limit", "5")
	if code != 0 {
		t.Fatal(out)
	}
	page := decode[model.ResultPage](t, out)
	if len(page.Items) != 5 {
		t.Errorf("items = %d, want 5", len(page.Items))
	}
}

func TestSearchText(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	out, _, code := runCLI(t, fake, "search", "laptop", "--format", "text")
	if code != 0 {
		t.Fatal(out)
	}
	lines := strings.Split(out, "\n")
	if !strings.HasPrefix(lines[0], "SKU") || !strings.Contains(out, "page 1 of 48") || !strings.Contains(out, "more: --page 2") {
		t.Errorf("text output:\n%s", out)
	}
	for _, l := range lines[1:26] {
		if n := len([]rune(strings.Fields(l)[0])); n == 0 {
			t.Errorf("empty line %q", l)
		}
	}
}

func TestSearchFallbackHint(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	out, _, code := runCLI(t, fake, "search", "5070 rtx", "--format", "text")
	if code != 0 || !strings.Contains(out, "hint: ") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestCategories(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	out, _, code := runCLI(t, fake, "categories")
	if code != 0 {
		t.Fatal(out)
	}
	res := decode[service.CategoriesResult](t, out)
	if res.Count < 100 || len(res.Categories) == 0 || len(res.Categories[0].Children) == 0 {
		t.Errorf("count = %d", res.Count)
	}
	out, _, _ = runCLI(t, fake, "categories", "--find", "monitor")
	res = decode[service.CategoriesResult](t, out)
	if len(res.Categories) == 0 || res.Categories[0].Slug != "monitori" {
		t.Errorf("find = %+v", res.Categories)
	}
	out, _, _ = runCLI(t, fake, "categories", "--flat")
	res = decode[service.CategoriesResult](t, out)
	if res.Count != len(res.Categories) {
		t.Errorf("flat count = %d, len = %d", res.Count, len(res.Categories))
	}
	for _, c := range res.Categories {
		if len(c.Children) > 0 {
			t.Fatalf("flat entry %s has children", c.Slug)
		}
	}
}

func TestCategoriesText(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	out, _, code := runCLI(t, fake, "categories", "--format", "text")
	if code != 0 {
		t.Fatal(out)
	}
	if !strings.Contains(out, "[group]") || !strings.Contains(out, "\n  laptopovi ") || !strings.Contains(out, " categories\n") {
		t.Errorf("tree output:\n%.600s", out)
	}
	out, _, _ = runCLI(t, fake, "categories", "--find", "qqqqzzzz", "--format", "text")
	if !strings.Contains(out, "hint: no category matches") {
		t.Errorf("no hint:\n%s", out)
	}
}

func TestFacets(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	out, _, code := runCLI(t, fake, "facets", "laptopovi")
	if code != 0 {
		t.Fatal(out)
	}
	f := decode[model.CategoryFacets](t, out)
	if f.Category.Slug != "laptopovi" || len(f.Facets) < 5 || f.PriceMax <= f.PriceMin {
		t.Errorf("facets = %+v", f)
	}
	out, _, _ = runCLI(t, fake, "facets", "laptopovi", "--format", "text")
	if !strings.Contains(out, "Laptopovi (laptopovi)") || !strings.Contains(out, "[prod[]]") || !strings.Contains(out, "ASUS") {
		t.Errorf("text:\n%s", out)
	}
}

func TestBrowse(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	out, errs, code := runCLI(t, fake, "browse", "laptopovi", "--filter", "Proizvodjač=ACER")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	page := decode[model.ResultPage](t, out)
	if page.Source != "browse" || page.Total == nil || *page.Total <= 0 || len(page.Items) == 0 {
		t.Errorf("page = %+v", page)
	}
	out, _, _ = runCLI(t, fake, "browse", "laptopovi", "--format", "text")
	if !strings.Contains(out, "total ") || !strings.HasPrefix(out, "SKU") {
		t.Errorf("text:\n%.300s", out)
	}
}

func TestBrowseErrors(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	_, errs, code := runCLI(t, fake, "browse", "laptopovi", "--sort", "cheapest")
	wantError(t, errs, code, "invalid_input", 1)
	_, errs, code = runCLI(t, fake, "browse", "no-such-category-zzz")
	wantError(t, errs, code, "not_found", 1)
	_, errs, code = runCLI(t, fake, "browse", "laptopovi-i-tableti")
	e := wantError(t, errs, code, "group_category", 1)
	if e.Candidates == nil {
		t.Error("group error has no candidates")
	}
}

func TestProductAndCompare(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	out, errs, code := runCLI(t, fake, "product", "358132")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	p := decode[service.ProductResult](t, out)
	if p.SKU != "358132" || p.Price == nil || len(p.Specs) == 0 {
		t.Errorf("product = %+v", p)
	}
	out, _, _ = runCLI(t, fake, "product", "358132", "--no-price")
	p = decode[service.ProductResult](t, out)
	if p.Price != nil {
		t.Errorf("price with --no-price: %+v", p.Price)
	}
	out, _, _ = runCLI(t, fake, "product", "358132", "--format", "text")
	for _, want := range []string{"SKU", "358132", "Price", "Ekran"} {
		if !strings.Contains(out, want) {
			t.Errorf("product text lacks %q:\n%s", want, out)
		}
	}

	out, errs, code = runCLI(t, fake, "compare", "358132", "333960")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	c := decode[service.CompareResult](t, out)
	if len(c.Products) != 2 || len(c.Rows) == 0 {
		t.Errorf("compare = %+v", c)
	}
	out, _, _ = runCLI(t, fake, "compare", "358132", "333960", "--format", "text")
	if !strings.Contains(out, "[1]") || !strings.Contains(out, "\n*  ") || !strings.Contains(out, "* = values differ") {
		t.Errorf("compare text:\n%.500s", out)
	}
}

func TestCompareNeedsTwoRefs(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	_, errs, code := runCLI(t, fake, "compare", "358132")
	wantError(t, errs, code, "invalid_input", 1)
}

func TestUsageErrors(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	for _, args := range [][]string{
		{"search"},
		{"search", "x", "--limit", "abc"},
		{"facets"},
		{"browse", "a", "b"},
		{"nonsense"},
		{"--format", "xml", "version"},
		{"categories", "extra"},
	} {
		_, errs, code := runCLI(t, fake, args...)
		wantError(t, errs, code, "invalid_input", 1)
	}
}

func TestInvalidBaseURL(t *testing.T) {
	var out, errb bytes.Buffer
	code := Run(context.Background(), []string{"--base-url", "not a url", "search", "x"}, &out, &errb)
	wantError(t, errb.String(), code, "invalid_input", 1)
}

func TestBlockedExitCode(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{Fault: fakesite.FaultChallenge})
	_, errs, code := runCLI(t, fake, "search", "laptop")
	wantError(t, errs, code, "blocked", 2)
}

func TestErrorIsJSONInTextMode(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	_, errs, code := runCLI(t, fake, "--format", "text", "browse", "no-such-category-zzz")
	wantError(t, errs, code, "not_found", 1)
}

func TestCanceled(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, errs, code := runCLIContext(t, ctx, fake, "search", "laptop")
	wantError(t, errs, code, CodeCanceled, 130)
}

func TestCache(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	dir := cacheDir(t)
	out, _, code := runCLI(t, fake, "cache", "path")
	if code != 0 || strings.TrimSpace(out) != dir {
		t.Fatalf("path = %q, want %q", out, dir)
	}
	out, errs, code := runCLI(t, fake, "cache", "refresh")
	if code != 0 {
		t.Fatalf("refresh exit %d: %s", code, errs)
	}
	if r := decode[map[string]any](t, out); r["refreshed"] != true || r["categories"].(float64) < 1 {
		t.Errorf("refresh = %v", r)
	}
	if _, err := filepath.Glob(filepath.Join(dir, "*")); err != nil {
		t.Fatal(err)
	}
	out, _, code = runCLI(t, fake, "cache", "clear")
	if code != 0 || decode[map[string]any](t, out)["cleared"] != true {
		t.Errorf("clear = %q", out)
	}
	out, _, _ = runCLI(t, fake, "cache", "refresh", "--format", "text")
	if !strings.HasPrefix(out, "refreshed ") {
		t.Errorf("text refresh = %q", out)
	}
	out, _, _ = runCLI(t, fake, "cache", "clear", "--format", "text")
	if !strings.HasPrefix(out, "cleared ") {
		t.Errorf("text clear = %q", out)
	}
}

func TestCacheRefreshBlocked(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{Fault: fakesite.FaultChallenge})
	_, errs, code := runCLI(t, fake, "cache", "refresh")
	wantError(t, errs, code, "blocked", 2)
}

func TestMCPCommandEndsAtEOF(t *testing.T) {
	// Under go test stdin is empty, so the server stops at once.
	fake := fakesite.NewT(t, fakesite.Options{})
	_, errs, code := runCLI(t, fake, "mcp")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("short", 70); got != "short" {
		t.Errorf("got %q", got)
	}
	long := strings.Repeat("š", 80)
	got := truncate(long, 70)
	if r := []rune(got); len(r) != 70 || r[69] != '…' {
		t.Errorf("got %q (%d runes)", got, len(r))
	}
	if got := truncate("a   b\n c", 70); got != "a b c" {
		t.Errorf("got %q", got)
	}
}

func TestWriteWrapped(t *testing.T) {
	var buf bytes.Buffer
	items := make([]string, 60)
	for i := range items {
		items[i] = "option"
	}
	writeWrapped(&buf, "  ", items)
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) < 3 {
		t.Fatalf("lines = %d", len(lines))
	}
	for _, l := range lines {
		if len(l) > wrapWidth+8 {
			t.Errorf("line too long: %d", len(l))
		}
	}
	if !strings.HasSuffix(lines[len(lines)-1], "option") {
		t.Errorf("last line = %q", lines[len(lines)-1])
	}
}

func TestPriceTextNil(t *testing.T) {
	if priceText(nil) != "-" {
		t.Error("nil price")
	}
}

func TestSkillInstall(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "skills", "bigbang")
	var out, errb bytes.Buffer
	if code := Run(context.Background(), []string{"skill", "install", "--dir", dir}, &out, &errb); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	got := decode[map[string]string](t, out.String())
	if got["path"] != filepath.Join(dir, "SKILL.md") {
		t.Errorf("path = %q", got["path"])
	}
	data, err := os.ReadFile(got["path"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "name: bigbang\n") || strings.Contains(string(data), "mcp__") {
		t.Errorf("frontmatter not rewritten:\n%.400s", data)
	}

	// Second install: refused without --force.
	out.Reset()
	errb.Reset()
	if code := Run(context.Background(), []string{"skill", "install", "--dir", dir}, &out, &errb); code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if !strings.Contains(errb.String(), `"invalid_input"`) {
		t.Errorf("stderr = %s", errb.String())
	}
	out.Reset()
	errb.Reset()
	if code := Run(context.Background(), []string{"skill", "install", "--dir", dir, "--force"}, &out, &errb); code != 0 {
		t.Fatalf("force: code %d: %s", code, errb.String())
	}
}

func TestSkillInstallDefaultDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	var out, errb bytes.Buffer
	if code := Run(context.Background(), []string{"skill", "install"}, &out, &errb); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "bigbang", "SKILL.md")); err != nil {
		t.Error(err)
	}
}
