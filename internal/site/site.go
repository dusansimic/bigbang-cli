// Package site is a thin layer over the client: one function per endpoint of
// bigbang.rs. Each function returns the raw bytes and the parsed result.
package site

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/parse"
	"github.com/dusansimic/bigbang-cli/internal/textnorm"
)

// Values the site accepts or needs.
const (
	DefaultSort   = "default"
	NoPriceLimit  = 99999999
	ctypeCategory = "c"
	displayList   = "list"
)

// Sorts are the valid values of sort_by.
var Sorts = []string{"default", "priceAsc", "priceDesc", "new", "name"}

// ErrInvalidQuery means the input of a site call is wrong. It is a bad input
// error, not a site error.
var ErrInvalidQuery = errors.New("site: invalid query")

// Getter is the part of client.Client that Site uses.
type Getter interface {
	Get(ctx context.Context, path string, query url.Values) ([]byte, error)
	RewriteURL(u string) string
}

// Site calls the endpoints of bigbang.rs.
type Site struct {
	g Getter
}

// New builds a Site over a client.
func New(g Getter) *Site { return &Site{g: g} }

// HomeResult is the home page.
type HomeResult struct {
	Raw        []byte
	Categories []model.Category // groups with their children
}

// Home fetches "/" and parses the category tree.
func (s *Site) Home(ctx context.Context) (HomeResult, error) {
	raw, err := s.g.Get(ctx, "/", nil)
	if err != nil {
		return HomeResult{}, err
	}
	cats, err := parse.Menu(raw)
	if err != nil {
		return HomeResult{}, err
	}
	return HomeResult{Raw: raw, Categories: cats}, nil
}

// CategoryResult is a category or group page.
type CategoryResult struct {
	Raw  []byte
	Info parse.CategoryInfo
}

// CategoryPage fetches "/<slug>". The slug can have a leading slash.
func (s *Site) CategoryPage(ctx context.Context, slug string) (CategoryResult, error) {
	slug = strings.Trim(strings.TrimSpace(slug), "/")
	if slug == "" {
		return CategoryResult{}, fmt.Errorf("%w: empty category slug", ErrInvalidQuery)
	}
	raw, err := s.g.Get(ctx, "/"+slug, nil)
	if err != nil {
		return CategoryResult{}, err
	}
	info, err := parse.CategoryPage(raw)
	if err != nil {
		return CategoryResult{}, err
	}
	return CategoryResult{Raw: raw, Info: info}, nil
}

// SearchResult is a /search page.
type SearchResult struct {
	Raw  []byte
	Page parse.SearchResult
}

// Search fetches "/search?q=<q>&page=<n>". The query is normalized (Cyrillic
// to Latin, trimmed). Page 1 sends no page parameter, as the site does.
func (s *Site) Search(ctx context.Context, q string, page int) (SearchResult, error) {
	q = textnorm.NormalizeQuery(q)
	if q == "" {
		return SearchResult{}, fmt.Errorf("%w: empty search text", ErrInvalidQuery)
	}
	if page < 0 {
		return SearchResult{}, fmt.Errorf("%w: page must be 1 or more", ErrInvalidQuery)
	}
	query := url.Values{"q": {q}}
	if page > 1 {
		query.Set("page", strconv.Itoa(page))
	}
	raw, err := s.g.Get(ctx, "/search", query)
	if err != nil {
		return SearchResult{}, err
	}
	res, err := parse.SearchPage(raw)
	if err != nil {
		return SearchResult{}, err
	}
	return SearchResult{Raw: raw, Page: res}, nil
}

// FilterQuery is the input of /ajax-filter.
type FilterQuery struct {
	CID  int
	Sort string // one of Sorts, empty = default
	// Filters holds facet parameters: "prod[]", "pp[]", "f_<id>[]" -> values.
	Filters   url.Values
	PriceFrom int // 0 = no lower limit
	PriceTo   int // 0 = no upper limit
	Page      int // 1-based, 0 = 1
}

// FiltersString builds the "filters" form string the site JS sends:
// cid=..&ctype=c&price_from=..&price_to=..&<facet params>. Facet parameters
// are sorted by name. Values keep their order.
func (q FilterQuery) FiltersString() string {
	priceTo := q.PriceTo
	if priceTo == 0 {
		priceTo = NoPriceLimit
	}
	var b strings.Builder
	fmt.Fprintf(&b, "cid=%d&ctype=%s&price_from=%d&price_to=%d", q.CID, ctypeCategory, max(q.PriceFrom, 0), priceTo)
	keys := make([]string, 0, len(q.Filters))
	for k := range q.Filters {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		for _, v := range q.Filters[k] {
			// Brackets stay as they are: the site reads "prod[]=4".
			b.WriteString("&" + k + "=" + url.QueryEscape(v))
		}
	}
	return b.String()
}

// Values builds the query of the /ajax-filter request.
func (q FilterQuery) Values() (url.Values, error) {
	if q.CID <= 0 {
		return nil, fmt.Errorf("%w: category id must be positive", ErrInvalidQuery)
	}
	sort := q.Sort
	if sort == "" {
		sort = DefaultSort
	}
	if !slices.Contains(Sorts, sort) {
		return nil, fmt.Errorf("%w: unknown sort %q (use %s)", ErrInvalidQuery, sort, strings.Join(Sorts, ", "))
	}
	if q.PriceFrom < 0 || q.PriceTo < 0 || q.Page < 0 {
		return nil, fmt.Errorf("%w: price and page must not be negative", ErrInvalidQuery)
	}
	if q.PriceTo > 0 && q.PriceFrom > q.PriceTo {
		return nil, fmt.Errorf("%w: price_from %d is above price_to %d", ErrInvalidQuery, q.PriceFrom, q.PriceTo)
	}
	for k := range q.Filters {
		if strings.ContainsAny(k, "&=") {
			return nil, fmt.Errorf("%w: bad filter name %q", ErrInvalidQuery, k)
		}
	}
	page := q.Page
	if page == 0 {
		page = 1
	}
	return url.Values{
		"filters": {q.FiltersString()},
		"display": {displayList},
		"sort_by": {sort},
		"paged":   {strconv.Itoa(page)},
	}, nil
}

// FilterResult is an /ajax-filter response.
type FilterResult struct {
	Raw      []byte
	Response parse.FilterResult
}

// Filter calls /ajax-filter.
func (s *Site) Filter(ctx context.Context, q FilterQuery) (FilterResult, error) {
	values, err := q.Values()
	if err != nil {
		return FilterResult{}, err
	}
	raw, err := s.g.Get(ctx, "/ajax-filter", values)
	if err != nil {
		return FilterResult{}, err
	}
	res, err := parse.FilterResponse(raw)
	if err != nil {
		return FilterResult{}, err
	}
	return FilterResult{Raw: raw, Response: res}, nil
}

// ProductResult is a product page.
type ProductResult struct {
	Raw     []byte
	Product model.Product
}

// Product fetches a product page by URL (any host form of bigbang.rs) or by
// path ("/laptopovi/name-358132").
func (s *Site) Product(ctx context.Context, urlOrPath string) (ProductResult, error) {
	target := strings.TrimSpace(urlOrPath)
	if target == "" {
		return ProductResult{}, fmt.Errorf("%w: empty product URL", ErrInvalidQuery)
	}
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") && !strings.HasPrefix(target, "/") {
		target = "/" + target
	}
	raw, err := s.g.Get(ctx, target, nil)
	if err != nil {
		return ProductResult{}, err
	}
	p, err := parse.Product(raw, canonicalProductURL(target))
	if err != nil {
		return ProductResult{}, err
	}
	return ProductResult{Raw: raw, Product: p}, nil
}

// canonicalProductURL returns the URL stored in the product: a path or a
// foreign-host URL is kept; the parser makes paths absolute on bigbang.rs.
func canonicalProductURL(target string) string {
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		return target
	}
	host := strings.ToLower(u.Hostname())
	if host == "bigbang.rs" || host == "www.bigbang.rs" {
		u.Scheme, u.Host = "https", "www.bigbang.rs"
		return u.String()
	}
	return target
}
