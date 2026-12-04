package site

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/dusansimic/bigbang-cli/internal/client"
)

const fixtureDir = "../../testdata/fixtures"

type recorder struct {
	mu    sync.Mutex
	paths []string // EscapedPath
	query []string // RawQuery
}

func (r *recorder) last() (string, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.paths) == 0 {
		return "", ""
	}
	return r.paths[len(r.paths)-1], r.query[len(r.query)-1]
}

// newSite starts a server that answers with the given fixture file.
func newSite(t *testing.T, file string) (*Site, *recorder) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(fixtureDir, file))
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.mu.Lock()
		rec.paths = append(rec.paths, r.URL.EscapedPath())
		rec.query = append(rec.query, r.URL.RawQuery)
		rec.mu.Unlock()
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	c, err := client.New(client.Options{BaseURL: srv.URL, RPS: -1})
	if err != nil {
		t.Fatal(err)
	}
	return New(c), rec
}

func TestHome(t *testing.T) {
	s, rec := newSite(t, "home.html")
	res, err := s.Home(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p, q := rec.last(); p != "/" || q != "" {
		t.Errorf("request = %q ?%q", p, q)
	}
	if len(res.Categories) != 20 || len(res.Raw) == 0 {
		t.Errorf("categories = %d raw = %d", len(res.Categories), len(res.Raw))
	}
}

func TestCategoryPage(t *testing.T) {
	s, rec := newSite(t, "category-laptopovi.html")
	for _, slug := range []string{"laptopovi", "/laptopovi", " laptopovi/ "} {
		res, err := s.CategoryPage(context.Background(), slug)
		if err != nil {
			t.Fatal(err)
		}
		if p, q := rec.last(); p != "/laptopovi" || q != "" {
			t.Errorf("slug %q: request = %q ?%q", slug, p, q)
		}
		if res.Info.CID != 2 {
			t.Errorf("cid = %d", res.Info.CID)
		}
	}
	if _, err := s.CategoryPage(context.Background(), " / "); !errors.Is(err, ErrInvalidQuery) {
		t.Errorf("empty slug err = %v", err)
	}
}

func TestSearchQueryStrings(t *testing.T) {
	s, rec := newSite(t, "search-laptop-p1.html")
	tests := []struct {
		q     string
		page  int
		query string
	}{
		{"laptop", 0, "q=laptop"},
		{"laptop", 1, "q=laptop"},
		{"laptop", 48, "page=48&q=laptop"},
		{"  rtx   5070 ", 2, "page=2&q=rtx+5070"},
		{"лаптоп", 1, "q=laptop"},
		{"logitech miš", 1, "q=logitech+mi%C5%A1"},
	}
	for _, tt := range tests {
		res, err := s.Search(context.Background(), tt.q, tt.page)
		if err != nil {
			t.Fatal(err)
		}
		if p, q := rec.last(); p != "/search" || q != tt.query {
			t.Errorf("Search(%q,%d): request = %q ?%q, want ?%q", tt.q, tt.page, p, q, tt.query)
		}
		if len(res.Page.Cards) != 25 || res.Page.Pages != 48 {
			t.Errorf("cards=%d pages=%d", len(res.Page.Cards), res.Page.Pages)
		}
	}
	if _, err := s.Search(context.Background(), "   ", 1); !errors.Is(err, ErrInvalidQuery) {
		t.Errorf("empty query err = %v", err)
	}
	if _, err := s.Search(context.Background(), "a", -1); !errors.Is(err, ErrInvalidQuery) {
		t.Errorf("negative page err = %v", err)
	}
}

func TestFilterQueryStrings(t *testing.T) {
	tests := []struct {
		name  string
		q     FilterQuery
		query string // exact raw query sent
	}{
		{
			"default (matches fixture ajax-laptopovi-default)",
			FilterQuery{CID: 2},
			"display=list&filters=cid%3D2%26ctype%3Dc%26price_from%3D0%26price_to%3D99999999&paged=1&sort_by=default",
		},
		{
			"brand filter (matches fixture ajax-laptopovi-brand4)",
			FilterQuery{CID: 2, Filters: url.Values{"prod[]": {"4"}}},
			"display=list&filters=cid%3D2%26ctype%3Dc%26price_from%3D0%26price_to%3D99999999%26prod%5B%5D%3D4&paged=1&sort_by=default",
		},
		{
			"price asc (matches fixture ajax-laptopovi-priceasc)",
			FilterQuery{CID: 2, Sort: "priceAsc"},
			"display=list&filters=cid%3D2%26ctype%3Dc%26price_from%3D0%26price_to%3D99999999&paged=1&sort_by=priceAsc",
		},
		{
			"page 2",
			FilterQuery{CID: 22, Page: 2},
			"display=list&filters=cid%3D22%26ctype%3Dc%26price_from%3D0%26price_to%3D99999999&paged=2&sort_by=default",
		},
		{
			"price range",
			FilterQuery{CID: 2, PriceFrom: 1, PriceTo: 2},
			"display=list&filters=cid%3D2%26ctype%3Dc%26price_from%3D1%26price_to%3D2&paged=1&sort_by=default",
		},
		{
			"several groups sorted by name, values keep order",
			FilterQuery{CID: 2, Sort: "new", Filters: url.Values{"prod[]": {"19", "4"}, "f_1[]": {"3085"}, "pp[]": {"1"}}},
			"display=list&filters=cid%3D2%26ctype%3Dc%26price_from%3D0%26price_to%3D99999999%26f_1%5B%5D%3D3085%26pp%5B%5D%3D1%26prod%5B%5D%3D19%26prod%5B%5D%3D4&paged=1&sort_by=new",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, rec := newSite(t, "ajax-laptopovi-default.json")
			if _, err := s.Filter(context.Background(), tt.q); err != nil {
				t.Fatal(err)
			}
			p, q := rec.last()
			if p != "/ajax-filter" || q != tt.query {
				t.Errorf("request = %q ?%q\nwant ?%q", p, q, tt.query)
			}
		})
	}
}

func TestFiltersString(t *testing.T) {
	got := FilterQuery{CID: 2, Filters: url.Values{"prod[]": {"4"}, "f_1[]": {"3085"}}}.FiltersString()
	want := "cid=2&ctype=c&price_from=0&price_to=99999999&f_1[]=3085&prod[]=4"
	if got != want {
		t.Errorf("FiltersString = %q, want %q", got, want)
	}
}

func TestFilterParsesResponse(t *testing.T) {
	s, _ := newSite(t, "ajax-laptopovi-default.json")
	res, err := s.Filter(context.Background(), FilterQuery{CID: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res.Response.Total != 568 || len(res.Response.Cards) != 25 || len(res.Raw) == 0 {
		t.Errorf("%+v", res.Response)
	}

	s, _ = newSite(t, "ajax-zero.json")
	res, err = s.Filter(context.Background(), FilterQuery{CID: 2, PriceFrom: 1, PriceTo: 2})
	if err != nil || res.Response.Total != 0 || len(res.Response.Cards) != 0 {
		t.Errorf("zero: %+v, %v", res.Response, err)
	}
}

func TestFilterInvalid(t *testing.T) {
	s, rec := newSite(t, "ajax-zero.json")
	bad := []FilterQuery{
		{},
		{CID: -1},
		{CID: 2, Sort: "random"},
		{CID: 2, PriceFrom: -1},
		{CID: 2, PriceTo: -5},
		{CID: 2, Page: -1},
		{CID: 2, PriceFrom: 10, PriceTo: 5},
		{CID: 2, Filters: url.Values{"a=b": {"1"}}},
	}
	for _, q := range bad {
		if _, err := s.Filter(context.Background(), q); !errors.Is(err, ErrInvalidQuery) {
			t.Errorf("Filter(%+v) err = %v, want ErrInvalidQuery", q, err)
		}
	}
	if p, _ := rec.last(); p != "" {
		t.Errorf("invalid input must not send a request, got %q", p)
	}
}

func TestProduct(t *testing.T) {
	s, rec := newSite(t, "product-1.html")
	const wantPath = "/laptopovi/asus-vivobook-15-x1504va_bqa4105-%28full-hd-ips.-core-5-120u.-16gb.-512gb-ssd%29-358132"
	inputs := []string{
		"https://www.bigbang.rs" + wantPath,
		"https://bigbang.rs" + wantPath,
		wantPath,
		"laptopovi/asus-vivobook-15-x1504va_bqa4105-%28full-hd-ips.-core-5-120u.-16gb.-512gb-ssd%29-358132",
	}
	for _, in := range inputs {
		res, err := s.Product(context.Background(), in)
		if err != nil {
			t.Fatalf("Product(%q): %v", in, err)
		}
		if p, q := rec.last(); p != wantPath || q != "" {
			t.Errorf("Product(%q): request = %q ?%q", in, p, q)
		}
		if res.Product.SKU != "358132" || res.Product.Name == "" || len(res.Product.Specs) == 0 {
			t.Errorf("Product(%q) = %+v", in, res.Product)
		}
		if res.Product.URL != "https://www.bigbang.rs"+wantPath {
			t.Errorf("Product(%q) URL = %q", in, res.Product.URL)
		}
	}
	if _, err := s.Product(context.Background(), " "); !errors.Is(err, ErrInvalidQuery) {
		t.Errorf("empty err = %v", err)
	}
}

func TestProductForeignHost(t *testing.T) {
	s, _ := newSite(t, "product-1.html")
	if _, err := s.Product(context.Background(), "https://example.com/x-1"); !errors.Is(err, client.ErrForeignHost) {
		t.Errorf("err = %v, want ErrForeignHost", err)
	}
}

func TestErrorsPassThrough(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c, _ := client.New(client.Options{BaseURL: srv.URL, RPS: -1})
	s := New(c)
	ctx := context.Background()
	var se *client.StatusError
	if _, err := s.Home(ctx); !errors.As(err, &se) {
		t.Errorf("Home err = %v", err)
	}
	if _, err := s.CategoryPage(ctx, "x"); !errors.As(err, &se) {
		t.Errorf("CategoryPage err = %v", err)
	}
	if _, err := s.Search(ctx, "x", 1); !errors.As(err, &se) {
		t.Errorf("Search err = %v", err)
	}
	if _, err := s.Filter(ctx, FilterQuery{CID: 1}); !errors.As(err, &se) {
		t.Errorf("Filter err = %v", err)
	}
	if _, err := s.Product(ctx, "/x-1"); !errors.As(err, &se) {
		t.Errorf("Product err = %v", err)
	}
}
