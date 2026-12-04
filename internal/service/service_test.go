package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/dusansimic/bigbang-cli/internal/catalog"
	"github.com/dusansimic/bigbang-cli/internal/client"
	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/parse"
	"github.com/dusansimic/bigbang-cli/internal/site"
)

func price(n int64) *model.Price {
	return &model.Price{Amount: n * 100, Formatted: fmt.Sprintf("%d,00 RSD", n)}
}

func cards(prefix string, from, n int) []model.Card {
	out := make([]model.Card, n)
	for i := range out {
		out[i] = model.Card{SKU: fmt.Sprint(from + i), Name: fmt.Sprintf("%s %d", prefix, from+i), URL: fmt.Sprintf("https://www.bigbang.rs/x/%s-%d", prefix, from+i), Price: price(int64(from + i))}
	}
	return out
}

type fakeSite struct {
	mu       sync.Mutex
	searches []string
	filters  []site.FilterQuery
	products []string

	search  func(q string, page int) (parse.SearchResult, error)
	filter  func(q site.FilterQuery) (parse.FilterResult, error)
	product func(u string) (model.Product, error)
	active  atomic.Int32
	maxSeen atomic.Int32
}

func (f *fakeSite) Search(ctx context.Context, q string, page int) (site.SearchResult, error) {
	f.mu.Lock()
	f.searches = append(f.searches, fmt.Sprintf("%s|%d", q, page))
	f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return site.SearchResult{}, err
	}
	r, err := f.search(q, page)
	return site.SearchResult{Page: r}, err
}

func (f *fakeSite) Filter(ctx context.Context, q site.FilterQuery) (site.FilterResult, error) {
	f.mu.Lock()
	f.filters = append(f.filters, q)
	f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return site.FilterResult{}, err
	}
	r, err := f.filter(q)
	return site.FilterResult{Response: r}, err
}

func (f *fakeSite) Product(ctx context.Context, u string) (site.ProductResult, error) {
	n := f.active.Add(1)
	defer f.active.Add(-1)
	for {
		m := f.maxSeen.Load()
		if n <= m || f.maxSeen.CompareAndSwap(m, n) {
			break
		}
	}
	f.mu.Lock()
	f.products = append(f.products, u)
	f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return site.ProductResult{}, err
	}
	p, err := f.product(u)
	return site.ProductResult{Product: p}, err
}

type fakeCat struct {
	tree        []model.Category
	facets      map[string]model.CategoryFacets
	refreshed   map[string]model.CategoryFacets // returned after Invalidate
	invalidated []string
	facetCalls  int
	resolveErr  error
	treeErr     error
}

func (c *fakeCat) Categories(context.Context) ([]model.Category, error) { return c.tree, c.treeErr }

func (c *fakeCat) Resolve(_ context.Context, arg string) (model.Category, error) {
	if c.resolveErr != nil {
		return model.Category{}, c.resolveErr
	}
	return catalogResolve(c.tree, arg)
}

func catalogResolve(tree []model.Category, arg string) (model.Category, error) {
	for _, c := range catalog.Flatten(tree) {
		if c.Slug == arg {
			return c, nil
		}
	}
	if found := catalog.Find(tree, arg); len(found) == 1 {
		return found[0], nil
	} else if len(found) > 1 {
		return model.Category{}, &catalog.AmbiguousError{Arg: arg, Candidates: found}
	}
	return model.Category{}, &catalog.NotFoundError{Arg: arg}
}

func (c *fakeCat) Facets(_ context.Context, slug string) (model.CategoryFacets, error) {
	c.facetCalls++
	f, ok := c.facets[slug]
	if !ok {
		return model.CategoryFacets{}, errors.New("no facets")
	}
	return f, nil
}

func (c *fakeCat) Invalidate(slug string) error {
	c.invalidated = append(c.invalidated, slug)
	if r, ok := c.refreshed[slug]; ok {
		c.facets[slug] = r
	}
	return nil
}

func testFacets(brandValue string) model.CategoryFacets {
	return model.CategoryFacets{
		Category: model.Category{Slug: "laptopovi", Name: "Laptopovi", ID: 2},
		PriceMin: 1, PriceMax: 100,
		Facets: []model.Facet{
			{Param: "prod[]", Label: "Proizvodjač", Options: []model.FacetOption{{Value: brandValue, Label: "ACER"}, {Value: "5", Label: "ASUS"}, {Value: "6", Label: "ASUS ROG"}}},
			{Param: "f_1[]", Label: "Veličina ekrana", Options: []model.FacetOption{{Value: "10", Label: "15.6 inča"}, {Value: "11", Label: "17 inča"}}},
			{Param: "f_2[]", Label: "RAM memorija", Options: []model.FacetOption{{Value: "20", Label: "16 GB"}, {Value: "21", Label: "32 GB"}}},
			{Param: "f_3[]", Label: "RAM tip", Options: []model.FacetOption{{Value: "30", Label: "DDR5"}}},
		},
	}
}

func newFakeCat() *fakeCat {
	mk := func(slug, name string) model.Category { return model.Category{Slug: slug, Name: name} }
	grp := mk("laptopovi-i-tableti", "Laptopovi i tableti")
	grp.Children = []model.Category{mk("laptopovi", "Laptopovi"), mk("tableti", "Tableti")}
	grp2 := mk("racunari", "Računari")
	grp2.Children = []model.Category{mk("monitori", "Monitori"), mk("nosaci-za-monitore", "Nosači za monitore")}
	return &fakeCat{
		tree:   []model.Category{grp, grp2},
		facets: map[string]model.CategoryFacets{"laptopovi": testFacets("4")},
	}
}

func hasHint(hints []string, sub string) bool {
	return slices.ContainsFunc(hints, func(h string) bool { return strings.Contains(h, sub) })
}

func wantCode(t *testing.T, err error, code string) *Error {
	t.Helper()
	var se *Error
	if !errors.As(err, &se) || se.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
	return se
}

func TestSearchBasic(t *testing.T) {
	fs := &fakeSite{search: func(_ string, page int) (parse.SearchResult, error) {
		return parse.SearchResult{Cards: cards("a", page*100, 25), Page: page, Pages: 3, HasMore: page < 3}, nil
	}}
	svc := New(fs, newFakeCat())
	res, err := svc.Search(context.Background(), SearchInput{Query: "  Monitor  "})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 25 || res.Pages != 3 || !res.HasMore || res.Source != "search" || res.Page != 1 {
		t.Fatalf("res = %+v", res)
	}
	if !hasHint(res.Hints, "try: bigbang browse monitori") {
		t.Fatalf("hints = %v", res.Hints)
	}
	if fs.searches[0] != "Monitor|1" {
		t.Fatalf("searches = %v", fs.searches)
	}

	// Limit 60 -> 3 pages, cut to 60.
	fs.searches = nil
	res, err = svc.Search(context.Background(), SearchInput{Query: "x", Limit: 60})
	if err != nil || len(res.Items) != 60 || len(fs.searches) != 3 || !res.HasMore {
		t.Fatalf("limit 60: err=%v items=%d searches=%v", err, len(res.Items), fs.searches)
	}
	// Limit 500 is lowered to 100 = 4 pages.
	fs.searches = nil
	res, err = svc.Search(context.Background(), SearchInput{Query: "x", Limit: 500})
	if err != nil || len(res.Items) != 75 || len(fs.searches) != 3 || !hasHint(res.Hints, "lowered") {
		t.Fatalf("limit 500: err=%v items=%d searches=%v hints=%v", err, len(res.Items), fs.searches, res.Hints)
	}
	// Limit below a page truncates.
	res, err = svc.Search(context.Background(), SearchInput{Query: "x", Limit: 5, Page: 3})
	if err != nil || len(res.Items) != 5 || !res.HasMore || res.Page != 3 {
		t.Fatalf("limit 5: %v %+v", err, res)
	}
}

func TestSearchInputErrors(t *testing.T) {
	svc := New(&fakeSite{}, newFakeCat())
	for _, in := range []SearchInput{{Query: " "}, {Query: "x", Page: -1}, {Query: "x", Limit: -1}} {
		_, err := svc.Search(context.Background(), in)
		_ = wantCode(t, err, CodeInvalidInput)
	}
}

func TestSearchFallbacks(t *testing.T) {
	hits := map[string]bool{"rtx 5070": true}
	fs := &fakeSite{search: func(q string, _ int) (parse.SearchResult, error) {
		if hits[q] {
			return parse.SearchResult{Cards: cards("g", 1, 3), Page: 1, Pages: 1}, nil
		}
		return parse.SearchResult{Page: 1}, nil
	}}
	svc := New(fs, newFakeCat())
	res, err := svc.Search(context.Background(), SearchInput{Query: "5070 rtx"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 3 || !hasHint(res.Hints, `reordered query "rtx 5070" gave 3`) {
		t.Fatalf("res = %+v", res)
	}
	if len(fs.searches) != 2 { // folded form equals the query: skipped
		t.Fatalf("searches = %v", fs.searches)
	}

	// Diacritics, reorder, longest word: all three tried, no hit.
	fs.searches = nil
	hits = map[string]bool{}
	res, err = svc.Search(context.Background(), SearchInput{Query: "123 miš a"})
	if err != nil || len(res.Items) != 0 || res.Items == nil {
		t.Fatalf("res = %+v err=%v", res, err)
	}
	if len(fs.searches) != 4 {
		t.Fatalf("searches = %v", fs.searches)
	}
	if !hasHint(res.Hints, `query without diacritics "123 mis a": 0 hits`) || !hasHint(res.Hints, `longest word "123": 0 hits`) {
		t.Fatalf("hints = %v", res.Hints)
	}

	// Page 2 with 0 items does not fall back.
	fs.searches = nil
	if _, err := svc.Search(context.Background(), SearchInput{Query: "5070 rtx", Page: 2}); err != nil || len(fs.searches) != 1 {
		t.Fatalf("page 2: %v %v", err, fs.searches)
	}

	// Fallback hit, then more pages use the winning query.
	fs.searches = nil
	hits = map[string]bool{"rtx 5070": true}
	fs.search = func(q string, page int) (parse.SearchResult, error) {
		if q == "rtx 5070" {
			return parse.SearchResult{Cards: cards("g", page*10, 25), Page: page, Pages: 2, HasMore: page < 2}, nil
		}
		return parse.SearchResult{Page: 1}, nil
	}
	res, err = svc.Search(context.Background(), SearchInput{Query: "5070 rtx", Limit: 50})
	if err != nil || len(res.Items) != 50 || fs.searches[len(fs.searches)-1] != "rtx 5070|2" {
		t.Fatalf("fallback paging: %v %d %v", err, len(res.Items), fs.searches)
	}
}

func TestSearchErrors(t *testing.T) {
	boom := &client.StatusError{StatusCode: 503, URL: "u"}
	fs := &fakeSite{search: func(string, int) (parse.SearchResult, error) { return parse.SearchResult{}, boom }}
	svc := New(fs, newFakeCat())
	_, err := svc.Search(context.Background(), SearchInput{Query: "x"})
	if se := wantCode(t, err, CodeSiteError); se.ExitCode() != 2 {
		t.Fatal("exit code")
	}

	// Error in a fallback and in a second page.
	fs.search = func(q string, _ int) (parse.SearchResult, error) {
		if q == "rtx 5070" {
			return parse.SearchResult{}, boom
		}
		return parse.SearchResult{Page: 1}, nil
	}
	_, err = svc.Search(context.Background(), SearchInput{Query: "5070 rtx"})
	_ = wantCode(t, err, CodeSiteError)

	fs.search = func(_ string, page int) (parse.SearchResult, error) {
		if page == 2 {
			return parse.SearchResult{}, boom
		}
		return parse.SearchResult{Cards: cards("a", 1, 25), Page: 1, Pages: 2, HasMore: true}, nil
	}
	_, err = svc.Search(context.Background(), SearchInput{Query: "x", Limit: 50})
	_ = wantCode(t, err, CodeSiteError)

	// Canceled context stops the fallbacks.
	ctx, cancel := context.WithCancel(context.Background())
	fs.search = func(_ string, _ int) (parse.SearchResult, error) {
		cancel()
		return parse.SearchResult{Page: 1}, nil
	}
	if _, err = svc.Search(ctx, SearchInput{Query: "5070 rtx"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestSearchHintsIgnoreTreeError(t *testing.T) {
	fc := newFakeCat()
	fc.treeErr = errors.New("no tree")
	fs := &fakeSite{search: func(string, int) (parse.SearchResult, error) {
		return parse.SearchResult{Cards: cards("a", 1, 2), Page: 1, Pages: 1}, nil
	}}
	res, err := New(fs, fc).Search(context.Background(), SearchInput{Query: "monitor"})
	if err != nil || hasHint(res.Hints, "try:") {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	// No close category name: no hint.
	res, _ = New(fs, newFakeCat()).Search(context.Background(), SearchInput{Query: "zzzzzz"})
	if hasHint(res.Hints, "try:") {
		t.Fatalf("hints = %v", res.Hints)
	}
}

func TestCategories(t *testing.T) {
	svc := New(&fakeSite{}, newFakeCat())
	ctx := context.Background()
	res, err := svc.Categories(ctx, CategoriesInput{})
	if err != nil || len(res.Categories) != 2 || res.Count != 6 || len(res.Categories[0].Children) != 2 {
		t.Fatalf("tree: %+v %v", res, err)
	}
	res, err = svc.Categories(ctx, CategoriesInput{Flat: true})
	if err != nil || res.Count != 6 || len(res.Categories[0].Children) != 0 {
		t.Fatalf("flat: %+v %v", res, err)
	}
	res, err = svc.Categories(ctx, CategoriesInput{Find: "monitor"})
	if err != nil || res.Count != 2 || res.Categories[0].Slug != "monitori" {
		t.Fatalf("find: %+v %v", res, err)
	}
	res, err = svc.Categories(ctx, CategoriesInput{Find: "zzz"})
	if err != nil || res.Count != 0 || len(res.Hints) == 0 {
		t.Fatalf("find none: %+v %v", res, err)
	}
	fc := newFakeCat()
	fc.treeErr = &client.StatusError{StatusCode: 500}
	_, err = New(&fakeSite{}, fc).Categories(ctx, CategoriesInput{})
	_ = wantCode(t, err, CodeSiteError)
}

func TestFacets(t *testing.T) {
	fc := newFakeCat()
	svc := New(&fakeSite{}, fc)
	f, err := svc.Facets(context.Background(), FacetsInput{Category: "laptopovi"})
	if err != nil || f.Category.Parent != "" || len(f.Facets) != 4 || f.Category.Name != "Laptopovi" {
		t.Fatalf("facets: %+v %v", f, err)
	}
	_, err = svc.Facets(context.Background(), FacetsInput{Category: "laptopovi-i-tableti"})
	se := wantCode(t, err, CodeGroupCategory)
	if ch, _ := se.Candidates.([]model.Category); len(ch) != 2 {
		t.Fatalf("candidates = %v", se.Candidates)
	}
	_, err = svc.Facets(context.Background(), FacetsInput{Category: ""})
	_ = wantCode(t, err, CodeInvalidInput)
	_, err = svc.Facets(context.Background(), FacetsInput{Category: "nema"})
	_ = wantCode(t, err, CodeNotFound)
	_, err = svc.Facets(context.Background(), FacetsInput{Category: "monitor"})
	_ = wantCode(t, err, CodeAmbiguous)
	_, err = svc.Facets(context.Background(), FacetsInput{Category: "tableti"}) // no facets in fake
	_ = wantCode(t, err, CodeSiteError)
}

func filterSite(total int) *fakeSite {
	return &fakeSite{filter: func(q site.FilterQuery) (parse.FilterResult, error) {
		pages := (total + 24) / 25
		n := min(25, max(0, total-(max(q.Page, 1)-1)*25))
		return parse.FilterResult{Total: total, Cards: cards("p", max(q.Page, 1)*100, n), Page: max(q.Page, 1), Pages: pages, HasMore: max(q.Page, 1) < pages}, nil
	}}
}

func TestBrowseFilters(t *testing.T) {
	fs := filterSite(60)
	svc := New(fs, newFakeCat())
	ctx := context.Background()
	res, err := svc.Browse(ctx, BrowseInput{
		Category: "laptopovi",
		Filters:  []string{"proizvodjac=acer", "Proizvođač=ASUS", "veličina ekrana=15.6 inca", "RAM memorija=16GB", "f_9=7", "pp[]=1", "prod=4"},
		MinPrice: 10, MaxPrice: 50, Sort: "price-asc",
	})
	if err != nil {
		t.Fatal(err)
	}
	q := fs.filters[0]
	want := url.Values{"prod[]": {"4", "5"}, "f_1[]": {"10"}, "f_2[]": {"20"}, "f_9[]": {"7"}, "pp[]": {"1"}}
	if q.CID != 2 || q.Sort != "priceAsc" || q.PriceFrom != 10 || q.PriceTo != 50 || !equalValues(q.Filters, want) {
		t.Fatalf("query = %+v", q)
	}
	if res.Total == nil || *res.Total != 60 || res.Pages != 3 || !res.HasMore || len(res.Items) != 25 {
		t.Fatalf("res = %+v", res)
	}
	bq := res.Query.(BrowseQuery)
	if bq.Sort != "price-asc" || bq.Category != "laptopovi" {
		t.Fatalf("query echo = %+v", bq)
	}

	// Limit 60 gives 3 pages.
	fs.filters = nil
	res, err = svc.Browse(ctx, BrowseInput{Category: "laptopovi", Limit: 60, Sort: "priceDesc"})
	if err != nil || len(res.Items) != 60 || len(fs.filters) != 3 || res.HasMore {
		t.Fatalf("limit 60: %v %d %d", err, len(res.Items), len(fs.filters))
	}
	// Limit above the cap.
	fs.filters = nil
	if res, err = svc.Browse(ctx, BrowseInput{Category: "laptopovi", Limit: 1000}); err != nil || !hasHint(res.Hints, "lowered") {
		t.Fatalf("cap: %v %v", err, res.Hints)
	}
	// Limit below a page.
	if res, err = svc.Browse(ctx, BrowseInput{Category: "laptopovi", Limit: 3, Page: 2}); err != nil || len(res.Items) != 3 || !res.HasMore || res.Page != 2 {
		t.Fatalf("limit 3: %v %+v", err, res)
	}
}

func TestBrowseFilterErrors(t *testing.T) {
	svc := New(filterSite(5), newFakeCat())
	ctx := context.Background()
	cases := []struct {
		filter string
		code   string
		msg    string
	}{
		{"Nema=ACER", CodeInvalidInput, "valid groups: "},
		{"Proizvodjač=LENOVO", CodeInvalidInput, "valid options: "},
		{"bad", CodeInvalidInput, "Group=Option"},
		{"=x", CodeInvalidInput, "Group=Option"},
		{"RAM=16 GB", CodeAmbiguous, "ambiguous"}, // two RAM groups, fuzzy
		{"Proizvodjač=ASU", CodeInvalidInput, ""},
	}
	for _, c := range cases {
		_, err := svc.Browse(ctx, BrowseInput{Category: "laptopovi", Filters: []string{c.filter}})
		if c.filter == "Proizvodjač=ASU" {
			// "ASU" is a prefix of ASUS (0.9) and ASUS ROG (0.9): ambiguous.
			_ = wantCode(t, err, CodeAmbiguous)
			continue
		}
		se := wantCode(t, err, c.code)
		if !strings.Contains(se.Message, c.msg) {
			t.Errorf("%q: message = %s", c.filter, se.Message)
		}
	}
	// Option ambiguity gives candidates.
	_, err := svc.Browse(ctx, BrowseInput{Category: "laptopovi", Filters: []string{"Proizvodjač=asus"}})
	if err != nil { // exact match "ASUS" wins
		t.Fatal(err)
	}
}

func TestBrowseInputErrors(t *testing.T) {
	svc := New(filterSite(5), newFakeCat())
	ctx := context.Background()
	for _, in := range []BrowseInput{
		{Category: "laptopovi", Sort: "cheapest"},
		{Category: "laptopovi", MinPrice: -1},
		{Category: "laptopovi", MinPrice: 5, MaxPrice: 2},
		{Category: "laptopovi", Limit: -2},
		{Category: ""},
		{Category: "laptopovi-i-tableti"},
	} {
		_, err := svc.Browse(ctx, in)
		var se *Error
		if !errors.As(err, &se) || se.ExitCode() != 1 {
			t.Errorf("%+v: err = %v", in, err)
		}
	}
	// Facets error, filter error.
	fc := newFakeCat()
	delete(fc.facets, "laptopovi")
	_, err := New(filterSite(5), fc).Browse(ctx, BrowseInput{Category: "laptopovi"})
	_ = wantCode(t, err, CodeSiteError)
	fs := &fakeSite{filter: func(site.FilterQuery) (parse.FilterResult, error) {
		return parse.FilterResult{}, &client.BlockedError{StatusCode: 403}
	}}
	_, err = New(fs, newFakeCat()).Browse(ctx, BrowseInput{Category: "laptopovi"})
	_ = wantCode(t, err, CodeBlocked)
	// Error on page 2.
	fs = &fakeSite{filter: func(q site.FilterQuery) (parse.FilterResult, error) {
		if q.Page == 2 {
			return parse.FilterResult{}, errors.New("boom")
		}
		return parse.FilterResult{Total: 50, Cards: cards("p", 1, 25), Page: 1, Pages: 2, HasMore: true}, nil
	}}
	_, err = New(fs, newFakeCat()).Browse(ctx, BrowseInput{Category: "laptopovi", Limit: 50})
	_ = wantCode(t, err, CodeSiteError)
}

func TestBrowseStaleFacets(t *testing.T) {
	fc := newFakeCat()
	fc.facets["laptopovi"] = testFacets("4")
	fc.refreshed = map[string]model.CategoryFacets{"laptopovi": testFacets("44")}
	fs := &fakeSite{filter: func(q site.FilterQuery) (parse.FilterResult, error) {
		if slices.Contains(q.Filters["prod[]"], "44") {
			return parse.FilterResult{Total: 7, Cards: cards("p", 1, 7), Page: 1, Pages: 1}, nil
		}
		return parse.FilterResult{}, nil
	}}
	res, err := New(fs, fc).Browse(context.Background(), BrowseInput{Category: "laptopovi", Filters: []string{"Proizvodjač=ACER"}})
	if err != nil || *res.Total != 7 || !hasHint(res.Hints, "stale") || len(fc.invalidated) != 1 || len(fs.filters) != 2 {
		t.Fatalf("res=%+v err=%v inv=%v", res, err, fc.invalidated)
	}

	// Same values after refresh: no second request.
	fc = newFakeCat()
	fs = &fakeSite{filter: func(site.FilterQuery) (parse.FilterResult, error) { return parse.FilterResult{}, nil }}
	res, err = New(fs, fc).Browse(context.Background(), BrowseInput{Category: "laptopovi", Filters: []string{"Proizvodjač=ACER"}})
	if err != nil || *res.Total != 0 || len(fs.filters) != 1 || len(fc.invalidated) != 1 || len(res.Hints) != 0 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	// Raw filters and no filters never refresh.
	fc = newFakeCat()
	res, err = New(fs, fc).Browse(context.Background(), BrowseInput{Category: "laptopovi", MinPrice: 1, MaxPrice: 2})
	if err != nil || len(fc.invalidated) != 0 || res.Items == nil {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	// Option gone after refresh.
	fc = newFakeCat()
	gone := testFacets("4")
	gone.Facets[0].Options = nil
	fc.refreshed = map[string]model.CategoryFacets{"laptopovi": gone}
	_, err = New(fs, fc).Browse(context.Background(), BrowseInput{Category: "laptopovi", Filters: []string{"Proizvodjač=ACER"}})
	_ = wantCode(t, err, CodeInvalidInput)
}

func TestProduct(t *testing.T) {
	card := model.Card{SKU: "358132", URL: "https://www.bigbang.rs/laptopovi/x-358132", Price: price(100), VIPPrice: price(90), OldPrice: price(120)}
	fs := &fakeSite{
		search: func(q string, _ int) (parse.SearchResult, error) {
			if q == "358132" {
				return parse.SearchResult{Cards: []model.Card{{SKU: "999"}, card}, Page: 1, Pages: 1}, nil
			}
			return parse.SearchResult{Page: 1}, nil
		},
		product: func(u string) (model.Product, error) {
			if strings.HasSuffix(u, "-404") {
				return model.Product{}, &client.StatusError{StatusCode: http.StatusNotFound, URL: u}
			}
			return model.Product{Name: "N", URL: u}, nil
		},
	}
	svc := New(fs, newFakeCat())
	ctx := context.Background()
	p, err := svc.Product(ctx, ProductInput{Ref: "358132"})
	if err != nil || p.Price == nil || p.Price.Amount != 10000 || p.VIPPrice == nil || p.OldPrice == nil || p.SKU != "358132" {
		t.Fatalf("p=%+v err=%v", p, err)
	}
	if fs.products[0] != card.URL {
		t.Fatalf("product url = %v", fs.products)
	}
	// URL form.
	p, err = svc.Product(ctx, ProductInput{Ref: "https://www.bigbang.rs/laptopovi/x-358132"})
	if err != nil || p.Price == nil {
		t.Fatalf("url: %+v %v", p, err)
	}
	// URL form with no_price: no search.
	fs.searches = nil
	p, err = svc.Product(ctx, ProductInput{Ref: "/laptopovi/x-358132", NoPrice: true})
	if err != nil || p.Price != nil || len(fs.searches) != 0 || !hasHint(p.Hints, "skipped") {
		t.Fatalf("no_price: %+v %v %v", p, err, fs.searches)
	}
	// No card with the SKU: price nil + hint.
	p, err = svc.Product(ctx, ProductInput{Ref: "/laptopovi/x-777"})
	if err != nil || p.Price != nil || !hasHint(p.Hints, "price not found") {
		t.Fatalf("no card: %+v %v", p, err)
	}
	// SKU unknown.
	_, err = svc.Product(ctx, ProductInput{Ref: "123456"})
	_ = wantCode(t, err, CodeNotFound)
	// 404 page.
	_, err = svc.Product(ctx, ProductInput{Ref: "/laptopovi/x-404", NoPrice: true})
	_ = wantCode(t, err, CodeNotFound)
	// Bad refs.
	for _, r := range []string{"", "abc", "/laptopovi/no-sku"} {
		_, err = svc.Product(ctx, ProductInput{Ref: r})
		_ = wantCode(t, err, CodeInvalidInput)
	}
	// Search error.
	fs.search = func(string, int) (parse.SearchResult, error) { return parse.SearchResult{}, errors.New("x") }
	_, err = svc.Product(ctx, ProductInput{Ref: "1"})
	_ = wantCode(t, err, CodeSiteError)
}

func specProduct(sku, name string, specs ...model.SpecSection) model.Product {
	return model.Product{SKU: sku, Name: name, URL: "https://www.bigbang.rs/x/n-" + sku, Specs: specs, Availability: "Na stanju"}
}

func TestCompare(t *testing.T) {
	products := map[string]model.Product{
		"1": specProduct("1", "A", model.SpecSection{Section: "Ekran", Items: []model.SpecItem{{Key: "Veličina", Value: "15.6"}, {Key: "Panel", Value: "IPS"}}}),
		"2": specProduct("2", "B", model.SpecSection{Section: "Ekran", Items: []model.SpecItem{{Key: "Veličina", Value: "15.6"}}}, model.SpecSection{Section: "RAM", Items: []model.SpecItem{{Key: "Kapacitet", Value: "16 GB"}, {Key: "Kapacitet", Value: "dual"}}}),
	}
	products["1"] = withBrand(products["1"], "ASUS")
	fs := &fakeSite{
		search: func(q string, _ int) (parse.SearchResult, error) {
			return parse.SearchResult{Cards: []model.Card{{SKU: q, URL: "/x/n-" + q, Price: price(int64(len(q)) * 10)}}, Page: 1, Pages: 1}, nil
		},
		product: func(u string) (model.Product, error) {
			sku := u[strings.LastIndex(u, "-")+1:]
			return products[sku], nil
		},
	}
	res, err := New(fs, newFakeCat()).Compare(context.Background(), CompareInput{Refs: []string{"1", "2", "https://www.bigbang.rs/x/n-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Products) != 3 || fs.maxSeen.Load() > 2 {
		t.Fatalf("products=%d maxSeen=%d", len(res.Products), fs.maxSeen.Load())
	}
	rows := map[string]CompareRow{}
	var keys []string
	for _, r := range res.Rows {
		rows[r.Section+"/"+r.Key] = r
		keys = append(keys, r.Section+"/"+r.Key)
	}
	if keys[0] != "/name" || !slices.Contains(keys, "/brand") || slices.Contains(keys, "/vip_price") {
		t.Fatalf("keys = %v", keys)
	}
	if !rows["/name"].Differs || rows["/availability"].Differs {
		t.Fatalf("rows = %+v", rows)
	}
	if r := rows["Ekran/Veličina"]; r.Differs || len(r.Values) != 3 {
		t.Fatalf("size row = %+v", r)
	}
	if r := rows["Ekran/Panel"]; !r.Differs || r.Values[1] != "" || r.Values[0] != "IPS" {
		t.Fatalf("panel row = %+v", r)
	}
	if r := rows["RAM/Kapacitet"]; r.Values[1] != "16 GB; dual" {
		t.Fatalf("ram row = %+v", r)
	}
}

func withBrand(p model.Product, b string) model.Product { p.Brand = b; return p }

func TestCompareErrors(t *testing.T) {
	fs := &fakeSite{
		search: func(q string, _ int) (parse.SearchResult, error) {
			return parse.SearchResult{Cards: []model.Card{{SKU: q, URL: "/x/n-" + q}}, Page: 1}, nil
		},
		product: func(u string) (model.Product, error) {
			if strings.HasSuffix(u, "-2") {
				return model.Product{}, &client.StatusError{StatusCode: 404, URL: u}
			}
			return model.Product{Name: "ok"}, nil
		},
	}
	svc := New(fs, newFakeCat())
	ctx := context.Background()
	for _, refs := range [][]string{nil, {"1"}, {"1", "2", "3", "4", "5", "6", "7"}, {"1", "bad"}} {
		_, err := svc.Compare(ctx, CompareInput{Refs: refs})
		_ = wantCode(t, err, CodeInvalidInput)
	}
	_, err := svc.Compare(ctx, CompareInput{Refs: []string{"1", "2", "3", "4"}})
	_ = wantCode(t, err, CodeNotFound)

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = svc.Compare(cctx, CompareInput{Refs: []string{"1", "3"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestToError(t *testing.T) {
	if ToError(nil) != nil {
		t.Fatal("nil")
	}
	cases := []struct {
		err  error
		code string
		exit int
	}{
		{&catalog.GroupError{Group: model.Category{Slug: "g"}}, CodeGroupCategory, 1},
		{fmt.Errorf("w: %w", site.ErrInvalidQuery), CodeInvalidInput, 1},
		{client.ErrForeignHost, CodeInvalidInput, 1},
		{catalog.ErrInvalidArg, CodeInvalidInput, 1},
		{&client.BlockedError{StatusCode: 403}, CodeBlocked, 2},
		{context.DeadlineExceeded, CodeSiteError, 2},
		{errors.New("x"), CodeSiteError, 2},
		{&catalog.NotFoundError{Arg: "x"}, CodeNotFound, 1},
	}
	for _, c := range cases {
		se := wantCode(t, ToError(c.err), c.code)
		if se.ExitCode() != c.exit || se.Error() == "" || !errors.Is(se, c.err) {
			t.Errorf("%v: exit=%d", c.err, se.ExitCode())
		}
	}
	orig := &Error{Code: CodeNotFound}
	if !errors.Is(ToError(fmt.Errorf("w: %w", orig)), orig) {
		t.Fatal("Error not kept")
	}
	if !errors.Is(ToError(context.Canceled), context.Canceled) {
		t.Fatal("canceled")
	}
}
