//go:build integration

package service_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dusansimic/bigbang-cli/internal/catalog"
	"github.com/dusansimic/bigbang-cli/internal/client"
	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/service"
	"github.com/dusansimic/bigbang-cli/internal/site"
	"github.com/dusansimic/bigbang-cli/internal/tools/fakesite"
)

const (
	skuAsus = "358132"
	skuDell = "333960"
)

type env struct {
	svc  *service.Service
	fake *fakesite.Server
	cat  *catalog.Catalog
	dir  string
}

type envOpts struct {
	fault   string
	slow    time.Duration
	timeout time.Duration
	retries int
}

func setup(t *testing.T, eo envOpts) *env {
	t.Helper()
	fake := fakesite.NewT(t, fakesite.Options{Fault: eo.fault, SlowDelay: eo.slow})
	c, err := client.New(client.Options{
		BaseURL:    fake.URL(),
		RPS:        -1,
		Timeout:    eo.timeout,
		MaxRetries: eo.retries,
		Backoff:    []time.Duration{time.Millisecond},
		Sleep: func(ctx context.Context, _ time.Duration) error {
			return ctx.Err()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := site.New(c)
	dir := filepath.Join(t.TempDir(), "cache")
	cat, err := catalog.New(s, catalog.Options{Dir: dir, BaseURL: fake.URL()})
	if err != nil {
		t.Fatal(err)
	}
	return &env{svc: service.New(s, cat), fake: fake, cat: cat, dir: dir}
}

func ctxT(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func wantCode(t *testing.T, err error, code string) *service.Error {
	t.Helper()
	var se *service.Error
	if !errors.As(err, &se) || se.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
	return se
}

func sortedAscending(items []model.Card) bool {
	var prev int64 = -1
	for _, it := range items {
		if it.Price == nil {
			return false
		}
		if it.Price.Amount < prev {
			return false
		}
		prev = it.Price.Amount
	}
	return len(items) > 0
}

func TestSearchHit(t *testing.T) {
	e := setup(t, envOpts{})
	res, err := e.svc.Search(ctxT(t), service.SearchInput{Query: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 25 || res.Pages != 48 || !res.HasMore || res.Source != "search" {
		t.Fatalf("items=%d pages=%d has_more=%v", len(res.Items), res.Pages, res.HasMore)
	}
	for _, it := range res.Items {
		if it.SKU == "" || it.Price == nil {
			t.Fatalf("bad card %+v", it)
		}
	}
	if !slices.ContainsFunc(res.Hints, func(h string) bool { return strings.HasPrefix(h, "try: bigbang browse ") }) {
		t.Logf("hints = %v", res.Hints) // depends on the tree; not an error
	}
	// Last page of the fixture.
	last, err := e.svc.Search(ctxT(t), service.SearchInput{Query: "laptop", Page: 48})
	if err != nil || last.HasMore || last.Page != 48 {
		t.Fatalf("last page: %v %+v", err, last)
	}
}

func TestSearchFallback(t *testing.T) {
	e := setup(t, envOpts{})
	res, err := e.svc.Search(ctxT(t), service.SearchInput{Query: "5070 rtx"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) == 0 {
		t.Fatal("no items from the reordered query")
	}
	if !slices.ContainsFunc(res.Hints, func(h string) bool { return strings.Contains(h, `reordered query "rtx 5070"`) }) {
		t.Fatalf("hints = %v", res.Hints)
	}
	st := e.fake.Stats()
	if st.Paths["/search"] != 2 {
		t.Fatalf("search requests = %d, want 2", st.Paths["/search"])
	}
	// Direct query needs no fallback and gives no fallback hint.
	res, err = e.svc.Search(ctxT(t), service.SearchInput{Query: "rtx 5070"})
	if err != nil || len(res.Items) == 0 || slices.ContainsFunc(res.Hints, func(h string) bool { return strings.Contains(h, "0 hits") }) {
		t.Fatalf("direct: %v %+v", err, res.Hints)
	}
}

func TestSearchNoHits(t *testing.T) {
	e := setup(t, envOpts{})
	res, err := e.svc.Search(ctxT(t), service.SearchInput{Query: "qqqq zzzz"})
	if err != nil || len(res.Items) != 0 || res.Items == nil {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if got := e.fake.Stats().Paths["/search"]; got > 4 {
		t.Fatalf("search requests = %d, want at most 4", got)
	}
	if len(res.Hints) == 0 {
		t.Fatal("want hints about the tries")
	}
}

func TestCategoriesAndFacets(t *testing.T) {
	e := setup(t, envOpts{})
	ctx := ctxT(t)
	tree, err := e.svc.Categories(ctx, service.CategoriesInput{})
	if err != nil || len(tree.Categories) != 20 {
		t.Fatalf("groups = %d err=%v", len(tree.Categories), err)
	}
	flat, err := e.svc.Categories(ctx, service.CategoriesInput{Find: "laptopovi"})
	if err != nil || flat.Count == 0 || flat.Categories[0].Slug != "laptopovi" {
		t.Fatalf("find: %+v %v", flat, err)
	}
	if got := e.fake.Stats().Paths["/"]; got != 1 {
		t.Fatalf("home requests = %d, want 1", got)
	}

	f, err := e.svc.Facets(ctx, service.FacetsInput{Category: "laptopovi"})
	if err != nil || f.Category.ID != 2 || len(f.Facets) != 11 {
		t.Fatalf("facets: id=%d n=%d err=%v", f.Category.ID, len(f.Facets), err)
	}
	if got := e.fake.Stats().Paths["/laptopovi"]; got != 1 {
		t.Fatalf("requests = %d", got)
	}
	// Second call, by name and by URL: no request.
	for _, arg := range []string{"laptopovi", "Laptopovi", e.fake.URL() + "/laptopovi", "https://www.bigbang.rs/laptopovi"} {
		if _, err := e.svc.Facets(ctx, service.FacetsInput{Category: arg}); err != nil {
			t.Fatalf("%s: %v", arg, err)
		}
	}
	if got := e.fake.Stats().Paths["/laptopovi"]; got != 1 {
		t.Fatalf("cache miss: requests = %d", got)
	}
	m, err := e.svc.Facets(ctx, service.FacetsInput{Category: "monitori"})
	if err != nil || len(m.Facets) != 16 {
		t.Fatalf("monitori: %d %v", len(m.Facets), err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "facets", "laptopovi.json")); err != nil {
		t.Fatal(err)
	}

	// A new process with the same cache dir makes no request at all.
	e.fake.ResetStats()
	c2, err := catalog.New(site.New(mustClient(t, e.fake.URL())), catalog.Options{Dir: e.dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c2.Facets(ctx, "laptopovi"); err != nil {
		t.Fatal(err)
	}
	if _, err := c2.Categories(ctx); err != nil {
		t.Fatal(err)
	}
	if st := e.fake.Stats(); st.Total != 0 {
		t.Fatalf("disk cache not used: %+v", st)
	}
	// Cache refresh and clear.
	if _, err := c2.Refresh(ctx); err != nil || e.fake.Stats().Paths["/"] != 1 {
		t.Fatalf("refresh: %v %+v", err, e.fake.Stats())
	}
	if err := c2.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := c2.Facets(ctx, "laptopovi"); err != nil || e.fake.Stats().Paths["/laptopovi"] != 1 {
		t.Fatalf("after clear: %v %+v", err, e.fake.Stats())
	}
}

func mustClient(t *testing.T, base string) *client.Client {
	t.Helper()
	c, err := client.New(client.Options{BaseURL: base, RPS: -1})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestBrowseDefaultAndPaging(t *testing.T) {
	e := setup(t, envOpts{})
	ctx := ctxT(t)
	res, err := e.svc.Browse(ctx, service.BrowseInput{Category: "laptopovi"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total == nil || *res.Total != 568 || len(res.Items) != 25 || !res.HasMore || res.Pages != 23 || res.Source != "browse" {
		t.Fatalf("total=%v items=%d pages=%d", res.Total, len(res.Items), res.Pages)
	}
	p2, err := e.svc.Browse(ctx, service.BrowseInput{Category: "laptopovi", Page: 2})
	if err != nil || p2.Page != 2 || len(p2.Items) != 25 || *p2.Total != 568 {
		t.Fatalf("page 2: %v %+v", err, p2)
	}
	if p2.Items[0].SKU == res.Items[0].SKU {
		t.Fatal("page 2 equals page 1")
	}
	// Limit 50 fetches pages 1 and 2.
	both, err := e.svc.Browse(ctx, service.BrowseInput{Category: "laptopovi", Limit: 50})
	if err != nil || len(both.Items) != 50 || both.Items[25].SKU != p2.Items[0].SKU {
		t.Fatalf("limit 50: %v %d", err, len(both.Items))
	}
}

func TestBrowseSortFilterPrice(t *testing.T) {
	e := setup(t, envOpts{})
	ctx := ctxT(t)
	asc, err := e.svc.Browse(ctx, service.BrowseInput{Category: "laptopovi", Sort: "price-asc"})
	if err != nil || !sortedAscending(asc.Items) {
		t.Fatalf("not ascending: %v", err)
	}
	f, _ := e.svc.Facets(ctx, service.FacetsInput{Category: "laptopovi"})
	brand := ""
	for _, fc := range f.Facets {
		if fc.Param == "prod[]" {
			brand = fc.Label
		}
	}
	if brand == "" {
		t.Fatal("no brand facet")
	}
	res, err := e.svc.Browse(ctx, service.BrowseInput{Category: "laptopovi", Filters: []string{strings.ToLower(brand) + "=acer"}})
	if err != nil {
		t.Fatal(err)
	}
	q := res.Query.(service.BrowseQuery)
	if !slices.Equal(q.Filters["prod[]"], []string{"4"}) {
		t.Fatalf("resolved filters = %v", q.Filters)
	}
	if res.Total == nil || *res.Total == 568 || *res.Total == 0 || len(res.Items) == 0 {
		t.Fatalf("brand filter total = %v", res.Total)
	}
	// Raw form gives the same request, so the same fixture.
	raw, err := e.svc.Browse(ctx, service.BrowseInput{Category: "laptopovi", Filters: []string{"prod[]=4"}})
	if err != nil || *raw.Total != *res.Total || raw.Items[0].SKU != res.Items[0].SKU {
		t.Fatalf("raw: %v", err)
	}
	// Unknown label lists valid groups and options.
	_, err = e.svc.Browse(ctx, service.BrowseInput{Category: "laptopovi", Filters: []string{"Nema=Nista"}})
	se := wantCode(t, err, service.CodeInvalidInput)
	if !strings.Contains(se.Message, brand) {
		t.Fatalf("message = %s", se.Message)
	}
	_, err = e.svc.Browse(ctx, service.BrowseInput{Category: "laptopovi", Filters: []string{brand + "=NEMA TAKVE"}})
	se = wantCode(t, err, service.CodeInvalidInput)
	if !strings.Contains(se.Message, "ACER") {
		t.Fatalf("message = %s", se.Message)
	}
}

func TestBrowseZero(t *testing.T) {
	e := setup(t, envOpts{})
	res, err := e.svc.Browse(ctxT(t), service.BrowseInput{Category: "laptopovi", MinPrice: 1, MaxPrice: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total == nil || *res.Total != 0 || len(res.Items) != 0 || res.Items == nil || res.HasMore {
		t.Fatalf("res = %+v", res)
	}
}

func TestBrowseStaleFacetRefresh(t *testing.T) {
	e := setup(t, envOpts{})
	ctx := ctxT(t)
	// Label filter with a combination the fixtures do not have: 0 results,
	// so the facets cache is refreshed once and the same query is not repeated.
	f, err := e.svc.Facets(ctx, service.FacetsInput{Category: "laptopovi"})
	if err != nil {
		t.Fatal(err)
	}
	opt := f.Facets[0].Options[0].Label
	e.fake.ResetStats()
	res, err := e.svc.Browse(ctx, service.BrowseInput{Category: "laptopovi", MinPrice: 1, MaxPrice: 2, Filters: []string{f.Facets[0].Label + "=" + opt}})
	if err != nil || *res.Total != 0 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if got := e.fake.Stats().Paths["/laptopovi"]; got != 1 {
		t.Fatalf("facets refetch = %d, want 1", got)
	}
	if got := e.fake.Stats().Paths["/ajax-filter"]; got != 1 {
		t.Fatalf("ajax requests = %d, want 1", got)
	}
}

func TestBrowseGroup(t *testing.T) {
	e := setup(t, envOpts{})
	_, err := e.svc.Browse(ctxT(t), service.BrowseInput{Category: "laptopovi-i-tableti"})
	se := wantCode(t, err, service.CodeGroupCategory)
	children, ok := se.Candidates.([]model.Category)
	if !ok || len(children) == 0 {
		t.Fatalf("candidates = %#v", se.Candidates)
	}
	if !slices.ContainsFunc(children, func(c model.Category) bool { return c.Slug == "laptopovi" }) {
		t.Fatalf("children = %v", children)
	}
	_, err = e.svc.Facets(ctxT(t), service.FacetsInput{Category: "laptopovi-i-tableti"})
	_ = wantCode(t, err, service.CodeGroupCategory)
	_, err = e.svc.Browse(ctxT(t), service.BrowseInput{Category: "nema-takve-kategorije"})
	_ = wantCode(t, err, service.CodeNotFound)
}

func TestProductBySKUAndURL(t *testing.T) {
	e := setup(t, envOpts{})
	ctx := ctxT(t)
	p, err := e.svc.Product(ctx, service.ProductInput{Ref: skuAsus})
	if err != nil {
		t.Fatal(err)
	}
	if p.SKU != skuAsus || p.Price == nil || p.Price.Amount <= 0 || len(p.Specs) == 0 || !strings.Contains(strings.ToLower(p.Name), "vivobook") {
		t.Fatalf("product = %+v", p.Product)
	}
	byURL, err := e.svc.Product(ctx, service.ProductInput{Ref: p.URL})
	if err != nil || byURL.Price == nil || byURL.Price.Amount != p.Price.Amount || byURL.Name != p.Name {
		t.Fatalf("by url: %v %+v", err, byURL.Product)
	}
	e.fake.ResetStats()
	np, err := e.svc.Product(ctx, service.ProductInput{Ref: p.URL, NoPrice: true})
	if err != nil || np.Price != nil || e.fake.Stats().Paths["/search"] != 0 {
		t.Fatalf("no price: %v %+v", err, e.fake.Stats())
	}
	_, err = e.svc.Product(ctx, service.ProductInput{Ref: "999999999"})
	_ = wantCode(t, err, service.CodeNotFound)
	_, err = e.svc.Product(ctx, service.ProductInput{Ref: "https://example.com/x/y-1"})
	_ = wantCode(t, err, service.CodeInvalidInput)
}

func TestCompare(t *testing.T) {
	e := setup(t, envOpts{})
	res, err := e.svc.Compare(ctxT(t), service.CompareInput{Refs: []string{skuAsus, skuDell}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Products) != 2 || res.Products[0].SKU != skuAsus || res.Products[1].SKU != skuDell {
		t.Fatalf("products = %+v", res.Products)
	}
	if res.Rows[0].Key != "name" || !res.Rows[0].Differs || len(res.Rows[0].Values) != 2 {
		t.Fatalf("first row = %+v", res.Rows[0])
	}
	var priceRow *service.CompareRow
	differs, same := 0, 0
	for i, r := range res.Rows {
		if r.Section == "" && r.Key == "price" {
			priceRow = &res.Rows[i]
		}
		if len(r.Values) != 2 {
			t.Fatalf("row %+v", r)
		}
		if r.Differs {
			differs++
		} else {
			same++
		}
	}
	if priceRow == nil || priceRow.Values[0] == "" || priceRow.Values[1] == "" {
		t.Fatalf("price row = %+v", priceRow)
	}
	if len(res.Rows) < 10 || differs == 0 {
		t.Fatalf("rows=%d differs=%d same=%d", len(res.Rows), differs, same)
	}
}

func TestFaults429Once(t *testing.T) {
	e := setup(t, envOpts{fault: fakesite.Fault429Once, retries: 3})
	res, err := e.svc.Search(ctxT(t), service.SearchInput{Query: "laptop"})
	if err != nil || len(res.Items) != 25 {
		t.Fatalf("res=%d err=%v", len(res.Items), err)
	}
	if got := e.fake.Stats().Paths["/search"]; got != 2 {
		t.Fatalf("requests = %d, want 2 (429 + retry)", got)
	}
}

func TestFaults503(t *testing.T) {
	e := setup(t, envOpts{fault: fakesite.Fault503, retries: 3})
	_, err := e.svc.Search(ctxT(t), service.SearchInput{Query: "laptop"})
	se := wantCode(t, err, service.CodeSiteError)
	if se.ExitCode() != 2 {
		t.Fatal("exit code")
	}
	if got := e.fake.Stats().Paths["/search"]; got != 4 {
		t.Fatalf("requests = %d, want 4 (1 + 3 retries)", got)
	}
}

func TestFaultChallenge(t *testing.T) {
	e := setup(t, envOpts{fault: fakesite.FaultChallenge, retries: 3})
	_, err := e.svc.Browse(ctxT(t), service.BrowseInput{Category: "laptopovi"})
	_ = wantCode(t, err, service.CodeBlocked)
	if got := e.fake.Stats().Total; got != 1 {
		t.Fatalf("requests = %d, want 1 (no retry on a block)", got)
	}
}

func TestFaultSlowTimeout(t *testing.T) {
	e := setup(t, envOpts{fault: fakesite.FaultSlow, slow: 3 * time.Second, timeout: 150 * time.Millisecond, retries: -1})
	start := time.Now()
	_, err := e.svc.Search(ctxT(t), service.SearchInput{Query: "laptop"})
	se := wantCode(t, err, service.CodeSiteError)
	if !strings.Contains(se.Message, "timed out") {
		t.Fatalf("message = %s", se.Message)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("timeout took too long")
	}
}

func TestContextCanceled(t *testing.T) {
	e := setup(t, envOpts{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := e.svc.Search(ctx, service.SearchInput{Query: "laptop"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestConcurrentCalls(t *testing.T) {
	e := setup(t, envOpts{})
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := e.svc.Browse(ctxT(t), service.BrowseInput{Category: "laptopovi"})
			errs <- err
		}()
		go func() {
			defer wg.Done()
			_, err := e.svc.Facets(ctxT(t), service.FacetsInput{Category: "monitori"})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}
