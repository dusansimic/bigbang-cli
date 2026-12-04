package catalog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/parse"
	"github.com/dusansimic/bigbang-cli/internal/site"
)

type fakeSite struct {
	homeCalls int
	pageCalls map[string]int
	home      []model.Category
	pages     map[string]parse.CategoryInfo
	err       error
}

func (f *fakeSite) Home(context.Context) (site.HomeResult, error) {
	f.homeCalls++
	if f.err != nil {
		return site.HomeResult{}, f.err
	}
	return site.HomeResult{Categories: f.home}, nil
}

func (f *fakeSite) CategoryPage(_ context.Context, slug string) (site.CategoryResult, error) {
	if f.pageCalls == nil {
		f.pageCalls = map[string]int{}
	}
	f.pageCalls[slug]++
	if f.err != nil {
		return site.CategoryResult{}, f.err
	}
	info, ok := f.pages[slug]
	if !ok {
		return site.CategoryResult{}, errors.New("no page")
	}
	return site.CategoryResult{Info: info}, nil
}

func newFake() *fakeSite {
	mk := func(slug, name, parent string) model.Category {
		return model.Category{Slug: slug, Name: name, URL: "https://www.bigbang.rs/" + slug, Parent: parent}
	}
	lap := mk("laptopovi", "Laptopovi", "laptopovi-i-tableti")
	tab := mk("tableti", "Tableti", "laptopovi-i-tableti")
	group := mk("laptopovi-i-tableti", "Laptopovi i tableti", "")
	group.Children = []model.Category{lap, tab}
	tv := mk("televizori", "Televizori", "tv")
	grp2 := mk("tv", "TV i audio", "")
	grp2.Children = []model.Category{
		tv, mk("monitori", "Monitori", "tv"), mk("nosaci-za-monitore", "Nosači za monitore", "tv"),
		mk("graficke-kartice", "Grafičke kartice", "tv"), tab,
	} // tableti appears twice
	return &fakeSite{
		home: []model.Category{group, grp2},
		pages: map[string]parse.CategoryInfo{
			"laptopovi": {CID: 2, Name: "Laptopovi", PriceMin: 10, PriceMax: 99, Facets: []model.Facet{
				{Param: "prod[]", Label: "Proizvodjač", Options: []model.FacetOption{{Value: "4", Label: "ACER"}}},
			}},
			"laptopovi-i-tableti": {Name: "Laptopovi i tableti"},
			"tv":                  {Name: "TV", Children: []model.Category{tv}},
		},
	}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newCatalog(t *testing.T, fs *fakeSite, mod func(*Options)) (*Catalog, *clock) {
	t.Helper()
	clk := &clock{t: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	opts := Options{Dir: filepath.Join(t.TempDir(), "cache"), Now: clk.now, BaseURL: "http://127.0.0.1:9999"}
	if mod != nil {
		mod(&opts)
	}
	c, err := New(fs, opts)
	if err != nil {
		t.Fatal(err)
	}
	return c, clk
}

func TestCategoriesTTL(t *testing.T) {
	fs := newFake()
	c, clk := newCatalog(t, fs, nil)
	ctx := context.Background()
	for range 3 {
		if _, err := c.Categories(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if fs.homeCalls != 1 {
		t.Fatalf("home calls = %d, want 1", fs.homeCalls)
	}
	// A second process (new Catalog, same dir) reads the disk cache.
	c2, err := New(fs, Options{Dir: c.Path(), Now: clk.now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c2.Categories(ctx); err != nil || fs.homeCalls != 1 {
		t.Fatalf("disk cache not used: err=%v calls=%d", err, fs.homeCalls)
	}
	clk.t = clk.t.Add(23 * time.Hour)
	if _, err := c.Categories(ctx); err != nil || fs.homeCalls != 1 {
		t.Fatalf("23h: calls=%d", fs.homeCalls)
	}
	clk.t = clk.t.Add(2 * time.Hour)
	if _, err := c.Categories(ctx); err != nil || fs.homeCalls != 2 {
		t.Fatalf("expired: calls=%d", fs.homeCalls)
	}
}

func TestCategoriesCorruptedAndNoCache(t *testing.T) {
	fs := newFake()
	c, _ := newCatalog(t, fs, nil)
	ctx := context.Background()
	if err := os.MkdirAll(c.Path(), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.Path(), treeFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Categories(ctx); err != nil || fs.homeCalls != 1 {
		t.Fatalf("corrupted: err=%v calls=%d", err, fs.homeCalls)
	}
	// The file is valid again.
	var tc treeCache
	if !readJSON(filepath.Join(c.Path(), treeFile), &tc) || len(tc.Categories) != 2 {
		t.Fatal("cache file not rewritten")
	}
	entries, _ := os.ReadDir(c.Path())
	for _, e := range entries {
		if e.Name() != treeFile {
			t.Fatalf("leftover file %s", e.Name())
		}
	}

	nfs := newFake()
	nc, _ := newCatalog(t, nfs, func(o *Options) { o.NoCache = true })
	if _, err := nc.Categories(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(nc.Path(), treeFile)); !os.IsNotExist(err) {
		t.Fatal("NoCache wrote a file")
	}
	// A fresh catalog does not read, even when a file exists.
	if err := writeJSON(filepath.Join(nc.Path(), treeFile), treeCache{FetchedAt: time.Now(), Categories: nfs.home}); err != nil {
		t.Fatal(err)
	}
	nc2, _ := newCatalog(t, nfs, func(o *Options) { o.NoCache = true; o.Dir = nc.Path() })
	nc2.now = func() time.Time { return time.Now() }
	if _, err := nc2.Categories(ctx); err != nil || nfs.homeCalls != 2 {
		t.Fatalf("NoCache read the file: calls=%d", nfs.homeCalls)
	}
}

func TestRefreshInvalidateClear(t *testing.T) {
	fs := newFake()
	c, _ := newCatalog(t, fs, nil)
	ctx := context.Background()
	_, _ = c.Categories(ctx)
	if _, err := c.Refresh(ctx); err != nil || fs.homeCalls != 2 {
		t.Fatalf("refresh: %v %d", err, fs.homeCalls)
	}
	if _, err := c.Facets(ctx, "laptopovi"); err != nil {
		t.Fatal(err)
	}
	if err := c.Invalidate("laptopovi"); err != nil {
		t.Fatal(err)
	}
	if err := c.Invalidate("laptopovi"); err != nil { // missing file is fine
		t.Fatal(err)
	}
	if _, err := c.Facets(ctx, "laptopovi"); err != nil || fs.pageCalls["laptopovi"] != 2 {
		t.Fatalf("facets after invalidate: %v %v", err, fs.pageCalls)
	}
	if err := c.Invalidate("../x"); !errors.Is(err, ErrInvalidArg) {
		t.Fatalf("bad slug: %v", err)
	}
	if err := c.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.Path(), treeFile)); !os.IsNotExist(err) {
		t.Fatal("tree file still exists")
	}
	if _, err := c.Categories(ctx); err != nil || fs.homeCalls != 3 {
		t.Fatalf("after clear: %v %d", err, fs.homeCalls)
	}
	fs.err = errors.New("boom")
	if _, err := c.Refresh(ctx); err == nil {
		t.Fatal("want error")
	}
}

func TestFacetsCacheAndErrors(t *testing.T) {
	fs := newFake()
	c, clk := newCatalog(t, fs, nil)
	ctx := context.Background()
	f, err := c.Facets(ctx, "Laptopovi/")
	if err != nil {
		t.Fatal(err)
	}
	if f.Category.ID != 2 || f.PriceMax != 99 || len(f.Facets) != 1 {
		t.Fatalf("facets = %+v", f)
	}
	if _, err := c.Facets(ctx, "laptopovi"); err != nil || fs.pageCalls["laptopovi"] != 1 {
		t.Fatalf("cache miss: %v %v", err, fs.pageCalls)
	}
	clk.t = clk.t.Add(25 * time.Hour)
	if _, err := c.Facets(ctx, "laptopovi"); err != nil || fs.pageCalls["laptopovi"] != 2 {
		t.Fatalf("expired: %v %v", err, fs.pageCalls)
	}
	// Corrupted facets file is fetched again.
	p := filepath.Join(c.Path(), facetsDir, "laptopovi.json")
	if err := os.WriteFile(p, []byte("xx"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Facets(ctx, "laptopovi"); err != nil || fs.pageCalls["laptopovi"] != 3 {
		t.Fatalf("corrupted: %v %v", err, fs.pageCalls)
	}

	if _, err := c.Facets(ctx, "../etc"); !errors.Is(err, ErrInvalidArg) {
		t.Fatalf("slug: %v", err)
	}
	if _, err := c.Facets(ctx, "nema"); err == nil {
		t.Fatal("want error from site")
	}

	// Group: children from the tree win.
	_, err = c.Facets(ctx, "laptopovi-i-tableti")
	var ge *GroupError
	if !errors.As(err, &ge) || len(ge.Children) != 2 || ge.Group.Slug != "laptopovi-i-tableti" {
		t.Fatalf("group error = %v", err)
	}
	if ge.Error() == "" {
		t.Fatal("empty message")
	}
	// Group not in the tree: page children.
	fs.pages["tv2"] = parse.CategoryInfo{Name: "TV2", Children: []model.Category{{Slug: "a"}}}
	_, err = c.Facets(ctx, "tv2")
	if !errors.As(err, &ge) || len(ge.Children) != 1 {
		t.Fatalf("group error = %v", err)
	}
}

func TestFacetsNoCache(t *testing.T) {
	fs := newFake()
	c, _ := newCatalog(t, fs, func(o *Options) { o.NoCache = true })
	ctx := context.Background()
	for range 2 {
		if _, err := c.Facets(ctx, "laptopovi"); err != nil {
			t.Fatal(err)
		}
	}
	if fs.pageCalls["laptopovi"] != 2 {
		t.Fatalf("calls = %d", fs.pageCalls["laptopovi"])
	}
	if _, err := os.Stat(filepath.Join(c.Path(), facetsDir)); !os.IsNotExist(err) {
		t.Fatal("NoCache wrote facets")
	}
}

func TestResolve(t *testing.T) {
	fs := newFake()
	c, _ := newCatalog(t, fs, nil)
	ctx := context.Background()
	ok := map[string]string{
		"laptopovi":                        "laptopovi",
		"LAPTOPOVI":                        "laptopovi",
		"https://www.bigbang.rs/laptopovi": "laptopovi",
		"https://www.bigbang.rs/laptopovi/?page=2": "laptopovi",
		"http://127.0.0.1:9999/televizori":         "televizori",
		"Graficke kartice":                         "graficke-kartice",
		"GRAFIČKE KARTICE":                         "graficke-kartice",
		"grafičke":                                 "graficke-kartice",
		"televizor":                                "televizori",
		"laptopovi i tableti":                      "laptopovi-i-tableti",
		"tableti":                                  "tableti",
		"графичке картице":                         "graficke-kartice",
	}
	for in, want := range ok {
		got, err := c.Resolve(ctx, in)
		if err != nil || got.Slug != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", in, got.Slug, err, want)
		}
	}
	g, _ := c.Resolve(ctx, "laptopovi-i-tableti")
	if len(g.Children) != 2 {
		t.Fatalf("group children = %d", len(g.Children))
	}

	// "monitor" matches "Monitori" and "Nosači za monitore" equally well.
	_, err := c.Resolve(ctx, "monitor")
	var amb *AmbiguousError
	if !errors.As(err, &amb) || len(amb.Candidates) < 2 || amb.Candidates[0].Slug != "monitori" {
		t.Fatalf("ambiguous = %v", err)
	}
	if amb.Error() == "" {
		t.Fatal("empty message")
	}

	_, err = c.Resolve(ctx, "kartica monitor")
	var nf *NotFoundError
	if !errors.As(err, &nf) {
		// "kartica" does not match "kartice" by prefix; either result is an error.
		t.Fatalf("want error, got %v", err)
	}
	if nf != nil && len(nf.Suggestions) == 0 {
		t.Fatal("want suggestions")
	}
	_, err = c.Resolve(ctx, "zzzz")
	if !errors.As(err, &nf) || len(nf.Suggestions) != 0 || nf.Error() == "" {
		t.Fatalf("not found = %v", err)
	}

	for _, bad := range []string{"", "  ", "https://example.com/laptopovi", "https://www.bigbang.rs/", "http://%zz"} {
		if _, err := c.Resolve(ctx, bad); !errors.Is(err, ErrInvalidArg) {
			t.Errorf("Resolve(%q) = %v, want ErrInvalidArg", bad, err)
		}
	}
	fs.err = errors.New("boom")
	c2, _ := newCatalog(t, fs, nil)
	if _, err := c2.Resolve(ctx, "laptopovi"); err == nil {
		t.Fatal("want site error")
	}
}

func TestResolveDuplicateNames(t *testing.T) {
	tree := []model.Category{{Slug: "g", Name: "G", Children: []model.Category{
		{Slug: "a", Name: "Ostalo"}, {Slug: "b", Name: "Ostalo"},
	}}}
	_, err := resolveIn(Flatten(tree), "ostalo")
	var amb *AmbiguousError
	if !errors.As(err, &amb) || len(amb.Candidates) != 2 {
		t.Fatalf("err = %v", err)
	}
}

func TestFlattenAndFind(t *testing.T) {
	fs := newFake()
	flat := Flatten(fs.home)
	seen := map[string]bool{}
	for _, c := range flat {
		if seen[c.Slug] {
			t.Fatalf("duplicate %s", c.Slug)
		}
		seen[c.Slug] = true
	}
	if len(flat) != 8 {
		t.Fatalf("flat = %d", len(flat))
	}
	// A leaf listed first is replaced by the group with the same slug.
	tree := []model.Category{
		{Slug: "x", Name: "X", Children: []model.Category{{Slug: "y", Name: "Y"}}},
		{Slug: "z", Name: "Z", Children: []model.Category{{Slug: "x", Name: "X"}}},
	}
	for _, c := range Flatten(tree) {
		if c.Slug == "x" && !IsGroup(c) {
			t.Fatal("group lost")
		}
	}
	got := Find(fs.home, "monitor")
	if len(got) < 2 || got[0].Slug != "monitori" {
		t.Fatalf("find = %v", got)
	}
	if len(Find(fs.home, "zzzz")) != 0 {
		t.Fatal("want none")
	}
}

func TestDefaultDir(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	c, err := New(newFake(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(c.Path()) != "bigbang" {
		t.Fatalf("path = %s", c.Path())
	}
}

func TestWriteJSONErrors(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(file, "x.json"), 1); err == nil {
		t.Fatal("want mkdir error")
	}
	if err := writeJSON(filepath.Join(dir, "x.json"), make(chan int)); err == nil {
		t.Fatal("want encode error")
	}
}
