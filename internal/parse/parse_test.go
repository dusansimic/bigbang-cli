package parse

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"

	"github.com/dusansimic/bigbang-cli/internal/model"
)

const fixtureDir = "../../testdata/fixtures"

type manifestEntry struct {
	Name string `json:"name"`
	File string `json:"file"`
	Path string `json:"path"`
}

func manifest(t *testing.T) []manifestEntry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtureDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entries []manifestEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatal(err)
	}
	return entries
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	for _, e := range manifest(t) {
		if e.Name == name {
			data, err := os.ReadFile(filepath.Join(fixtureDir, e.File))
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
	}
	t.Fatalf("fixture %q not in manifest", name)
	return nil
}

func docOf(t *testing.T, html string) *goquery.Document {
	t.Helper()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func amount(p *model.Price) int64 {
	if p == nil {
		return -1
	}
	return p.Amount
}

// TestEveryFixtureParses runs the matching parser on every fixture of the
// manifest and checks one key fact of each.
func TestEveryFixtureParses(t *testing.T) {
	for _, e := range manifest(t) {
		t.Run(e.Name, func(t *testing.T) {
			data := fixture(t, e.Name)
			switch {
			case e.Name == "home":
				groups, err := Menu(data)
				if err != nil || len(groups) != 20 {
					t.Fatalf("groups = %d, err = %v", len(groups), err)
				}
			case e.Name == "group-laptopovi-i-tableti":
				info, err := CategoryPage(data)
				if err != nil || !info.IsGroup() || len(info.Children) != 6 {
					t.Fatalf("info = %+v, err = %v", info, err)
				}
			case strings.HasPrefix(e.Name, "category-"):
				info, err := CategoryPage(data)
				if err != nil || info.CID == 0 || len(info.Facets) < 5 {
					t.Fatalf("cid = %d facets = %d, err = %v", info.CID, len(info.Facets), err)
				}
			case e.Name == "search-zero":
				res, err := SearchPage(data)
				if err != nil || len(res.Cards) != 0 {
					t.Fatalf("cards = %d, err = %v", len(res.Cards), err)
				}
			case strings.HasPrefix(e.Name, "search-"):
				res, err := SearchPage(data)
				if err != nil || len(res.Cards) == 0 {
					t.Fatalf("cards = %d, err = %v", len(res.Cards), err)
				}
			case e.Name == "ajax-zero":
				res, err := FilterResponse(data)
				if err != nil || res.Total != 0 || len(res.Cards) != 0 {
					t.Fatalf("res = %+v, err = %v", res, err)
				}
			case strings.HasPrefix(e.Name, "ajax-"):
				res, err := FilterResponse(data)
				if err != nil || res.Total == 0 || len(res.Cards) == 0 || len(res.Cards) > PageSize {
					t.Fatalf("total = %d cards = %d, err = %v", res.Total, len(res.Cards), err)
				}
				for _, c := range res.Cards {
					if c.SKU == "" || c.Name == "" || c.Price == nil || !strings.HasPrefix(c.URL, "https://") {
						t.Fatalf("incomplete card: %+v", c)
					}
				}
			case strings.HasPrefix(e.Name, "product-"):
				p, err := Product(data, "")
				if err != nil || p.SKU == "" || p.Name == "" || len(p.Specs) == 0 {
					t.Fatalf("product = %+v, err = %v", p, err)
				}
			default:
				t.Fatalf("fixture %q has no parser case in this test", e.Name)
			}
		})
	}
}

func TestSearchPageFirstPage(t *testing.T) {
	res, err := SearchPage(fixture(t, "search-laptop-p1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 25 || res.Page != 1 || res.Pages != 48 || !res.HasMore {
		t.Errorf("cards=%d page=%d pages=%d more=%v", len(res.Cards), res.Page, res.Pages, res.HasMore)
	}
	c := res.Cards[0]
	if c.SKU != "358132" || c.Category != "laptopovi" || amount(c.Price) != 5999000 ||
		c.Price.Formatted != "59.990,00 RSD" {
		t.Errorf("first card = %+v", c)
	}
	if len(c.Badges) != 1 || c.Badges[0] != "najtrazenije" {
		t.Errorf("badges = %v", c.Badges)
	}
	if !strings.HasPrefix(c.Summary, "Ekran Veličina ekrana: 15.6 inča") {
		t.Errorf("summary = %q", c.Summary)
	}
	if !strings.HasPrefix(c.Image, "https://www.bigbang.rs/upload/s/358132-") {
		t.Errorf("image = %q", c.Image)
	}
	wantURL := "https://www.bigbang.rs/laptopovi/asus-vivobook-15-x1504va_bqa4105-%28full-hd-ips.-core-5-120u.-16gb.-512gb-ssd%29-358132"
	if c.URL != wantURL {
		t.Errorf("url = %q", c.URL)
	}
}

func TestSearchPageLastPage48(t *testing.T) {
	res, err := SearchPage(fixture(t, "search-laptop-last"))
	if err != nil {
		t.Fatal(err)
	}
	// No "Poslednja strana" link on the last page: the page itself is the max.
	if res.Page != 48 || res.Pages != 48 || res.HasMore || len(res.Cards) != 12 {
		t.Errorf("page=%d pages=%d more=%v cards=%d", res.Page, res.Pages, res.HasMore, len(res.Cards))
	}
}

func TestSearchPageTwoPages(t *testing.T) {
	res, err := SearchPage(fixture(t, "search-rtx5070"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Pages != 2 || res.Page != 1 || !res.HasMore || len(res.Cards) != 25 {
		t.Errorf("%+v", res)
	}
}

func TestSearchPageZeroHits(t *testing.T) {
	res, err := SearchPage(fixture(t, "search-zero"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 0 || res.Cards == nil || res.Pages != 0 || res.HasMore {
		t.Errorf("%+v", res)
	}
}

func TestSearchPageSKUHit(t *testing.T) {
	for name, sku := range map[string]string{"search-sku-1": "358132", "search-sku-2": "333960"} {
		res, err := SearchPage(fixture(t, name))
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Cards) != 1 || res.Cards[0].SKU != sku || res.Cards[0].Price == nil ||
			res.Pages != 1 || res.HasMore {
			t.Errorf("%s: %+v", name, res)
		}
	}
	// Same price in the SKU search and in the listing: the join the service uses.
	res, _ := SearchPage(fixture(t, "search-sku-1"))
	if amount(res.Cards[0].Price) != 5999000 {
		t.Errorf("price = %v", res.Cards[0].Price)
	}
}

func TestSearchPageIgnoresCarousel(t *testing.T) {
	const page = `<html><body>
<div id="products">
 <a href="https://www.bigbang.rs/laptopovi/a-b-111" title="A" class="product"><div class="product__title">A</div>
  <div class="product__price"><div class="price"><span>1.000<sup>00</sup> RSD</span></div></div></a>
 <div class="pagination"><span class="current-page">1</span><a href="/search?q=a&page=2 " title="Strana 2">2</a></div>
</div>
<div class="swiper"><a href="https://www.bigbang.rs/laptopovi/c-d-222" title="C" class="product">
 <div class="product__title">C</div></a></div>
</body></html>`
	res, err := SearchPage([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 1 || res.Cards[0].SKU != "111" {
		t.Fatalf("cards = %+v", res.Cards)
	}
	if res.Pages != 2 || !res.HasMore {
		t.Errorf("pages=%d more=%v", res.Pages, res.HasMore)
	}
	// Without a scope both cards are found: the scope does the filtering.
	if all := Cards(docOf(t, page), ""); len(all) != 2 {
		t.Errorf("unscoped cards = %d, want 2", len(all))
	}
}

func TestCardsOutsideProductsOnRealPages(t *testing.T) {
	// Category and product pages carry carousels with the same card markup.
	for _, name := range []string{"category-laptopovi", "product-1"} {
		doc, err := goquery.NewDocumentFromReader(bytes.NewReader(fixture(t, name)))
		if err != nil {
			t.Fatal(err)
		}
		all, scoped := Cards(doc, ""), Cards(doc, SelSearchProducts)
		if len(all) == 0 || len(scoped) >= len(all) {
			t.Errorf("%s: all=%d scoped=%d", name, len(all), len(scoped))
		}
	}
}

func TestSearchPagePaginationFallbacks(t *testing.T) {
	tests := []struct {
		name       string
		pagination string
		page, last int
		more       bool
	}{
		{"none", ``, 1, 1, false},
		{"last link", `<div class="pagination"><span class="current-page">2</span><a href="/search?q=a&page=9" title="Poslednja strana">>></a></div>`, 2, 9, true},
		{"max link", `<div class="pagination"><span class="current-page">1</span><a href="/search?q=a&page=2 ">2</a><a href="/search?q=a&page=5 ">5</a></div>`, 1, 5, true},
		{"only current", `<div class="pagination"><span class="current-page">1</span></div>`, 1, 1, false},
		{"last page", `<div class="pagination"><a href="/search?q=a&page=3 ">3</a><span class="current-page">4</span></div>`, 4, 4, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := `<div id="products"><a href="/x/y-1" class="product" title="Y"></a>` + tt.pagination + `</div>`
			res, err := SearchPage([]byte(page))
			if err != nil {
				t.Fatal(err)
			}
			if res.Page != tt.page || res.Pages != tt.last || res.HasMore != tt.more {
				t.Errorf("page=%d pages=%d more=%v", res.Page, res.Pages, res.HasMore)
			}
		})
	}
}

func TestCardPriceVariants(t *testing.T) {
	wrap := func(price string) string {
		return `<a href="/laptopovi/x-y-77" title="T" class="product"><div class="product__title">T</div>
<div class="product__price"><div class="price">` + price + `</div></div></a>`
	}
	tests := []struct {
		name            string
		html            string
		price, vip, old int64
	}{
		{"A plain", `<span>59.990<sup>00</sup> RSD</span>`, 5999000, -1, -1},
		{"B vip", `<span>79.990<sup>00</sup> RSD</span><span class="" style="font-size:initial;color:#4e95d9;">VIP cena: 74.990<sup> 00</sup> RSD</span>`, 7999000, 7499000, -1},
		{"C old price dot format", `<s>64.694,00 RSD</s><span class="text-color-alert">57.999<sup>00</sup> RSD</span>`, 5799900, -1, 6469400},
		{"C old price comma thousands", `<s>64,990 RSD</s><span class="text-color-alert">59.990<sup>00</sup> RSD</span>`, 5999000, -1, 6499000},
		{"para", `<span>1.299<sup>90</sup> RSD</span>`, 129990, -1, -1},
		{"vip first in dom", `<span style="x">VIP cena: 1.000<sup>00</sup> RSD</span><span>2.000<sup>00</sup> RSD</span>`, 200000, 100000, -1},
		{"no price", ``, -1, -1, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cards := Cards(docOf(t, wrap(tt.html)), "")
			if len(cards) != 1 {
				t.Fatalf("cards = %d", len(cards))
			}
			c := cards[0]
			if amount(c.Price) != tt.price || amount(c.VIPPrice) != tt.vip || amount(c.OldPrice) != tt.old {
				t.Errorf("price=%d vip=%d old=%d, want %d %d %d",
					amount(c.Price), amount(c.VIPPrice), amount(c.OldPrice), tt.price, tt.vip, tt.old)
			}
		})
	}
}

func TestCardFallbacks(t *testing.T) {
	const card = `<a href="/monitori/m-n-5?x=1&amp;y=2" title="  Title   Attr " class="product">
 <div class="product__col_2"><div class="product__description">Line 1,
Line 2</div></div>
 <div class="product__extra">Extra</div>
 <img data-lazy-load-src="/upload/s/a.jpg"></a>`
	cards := Cards(docOf(t, card), "")
	if len(cards) != 1 {
		t.Fatalf("cards = %d", len(cards))
	}
	c := cards[0]
	if c.Name != "Title Attr" {
		t.Errorf("name = %q (want title attr fallback)", c.Name)
	}
	if c.Summary != "Line 1, Line 2" {
		t.Errorf("summary = %q (want description preferred)", c.Summary)
	}
	if c.URL != "https://www.bigbang.rs/monitori/m-n-5?x=1&y=2" || c.SKU != "5" || c.Category != "monitori" {
		t.Errorf("url/sku/category = %q %q %q", c.URL, c.SKU, c.Category)
	}
	if c.Image != "https://www.bigbang.rs/upload/s/a.jpg" {
		t.Errorf("image = %q", c.Image)
	}
	if c.Price != nil {
		t.Errorf("price = %+v, want nil", c.Price)
	}
}

func TestFilterResponseDefault(t *testing.T) {
	res, err := FilterResponse(fixture(t, "ajax-laptopovi-default"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 568 || res.Page != 1 || res.Pages != 23 || !res.HasMore || len(res.Cards) != 25 {
		t.Errorf("total=%d page=%d pages=%d more=%v cards=%d", res.Total, res.Page, res.Pages, res.HasMore, len(res.Cards))
	}
	// List cards: the summary comes from .product__description, the image from the gallery.
	c := res.Cards[0]
	if c.SKU != "358132" || !strings.HasPrefix(c.Summary, "Velicina ekrana: 15.6'',") ||
		!strings.Contains(c.Image, "/upload/s/358132-") {
		t.Errorf("card = %+v", c)
	}
}

func TestFilterResponseVariantsOnRealData(t *testing.T) {
	res, err := FilterResponse(fixture(t, "ajax-laptopovi-oldprice"))
	if err != nil {
		t.Fatal(err)
	}
	var vip, old *model.Card
	for i := range res.Cards {
		c := &res.Cards[i]
		if c.VIPPrice != nil && vip == nil {
			vip = c
		}
		if c.OldPrice != nil && old == nil {
			old = c
		}
	}
	if vip == nil || vip.SKU != "357791" || amount(vip.Price) != 7999000 || amount(vip.VIPPrice) != 7499000 {
		t.Errorf("vip card = %+v", vip)
	}
	if old == nil || old.SKU != "337311" || amount(old.Price) != 5799900 || amount(old.OldPrice) != 6469400 {
		t.Errorf("old price card = %+v", old)
	}
}

func TestFilterResponsePages(t *testing.T) {
	tests := []struct {
		name  string
		total int
		page  int
		pages int
		more  bool
	}{
		{"ajax-laptopovi-page2", 568, 2, 23, true},
		{"ajax-laptopovi-brand4", 46, 1, 2, true},
		{"ajax-monitori-default", 530, 1, 22, true},
	}
	for _, tt := range tests {
		res, err := FilterResponse(fixture(t, tt.name))
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != tt.total || res.Page != tt.page || res.Pages != tt.pages || res.HasMore != tt.more {
			t.Errorf("%s: %+v", tt.name, res)
		}
	}
}

func TestFilterResponsePriceAscSorted(t *testing.T) {
	res, err := FilterResponse(fixture(t, "ajax-laptopovi-priceasc"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(res.Cards); i++ {
		if amount(res.Cards[i].Price) < amount(res.Cards[i-1].Price) {
			t.Fatalf("not ascending at %d: %v < %v", i, res.Cards[i].Price, res.Cards[i-1].Price)
		}
	}
}

func TestFilterResponseZero(t *testing.T) {
	res, err := FilterResponse(fixture(t, "ajax-zero"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 0 || res.Cards == nil || len(res.Cards) != 0 || res.Pages != 0 || res.HasMore || res.Page != 1 {
		t.Errorf("%+v", res)
	}
}

func TestFilterResponseEdgeCases(t *testing.T) {
	// Total as JSON number, missing pagination.
	res, err := FilterResponse([]byte(`{"total":3,"html":"","pagination_html":""}`))
	if err != nil || res.Total != 3 || res.Pages != 1 || res.HasMore {
		t.Errorf("number total: %+v, %v", res, err)
	}
	// Pagination data-page larger than total/25.
	res, err = FilterResponse([]byte(`{"total":"30","html":"","pagination_html":"<div><span class=\"current-page\">1</span><a data-page=\"2\">2</a><a data-page=\"7\">7</a></div>"}`))
	if err != nil || res.Pages != 7 || !res.HasMore {
		t.Errorf("data-page: %+v, %v", res, err)
	}
	if _, err := FilterResponse([]byte(`not json`)); err == nil {
		t.Error("want error for bad json")
	}
	if _, err := FilterResponse([]byte(`{"total":"abc","html":""}`)); err == nil {
		t.Error("want error for bad total")
	}
	res, err = FilterResponse([]byte(`{"html":""}`))
	if err != nil || res.Total != 0 {
		t.Errorf("missing total: %+v, %v", res, err)
	}
}

func TestMenu(t *testing.T) {
	groups, err := Menu(fixture(t, "home"))
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 20 {
		t.Fatalf("groups = %d, want 20", len(groups))
	}
	links := len(groups)
	for _, g := range groups {
		if g.Slug == "" || g.Name == "" || !strings.HasPrefix(g.URL, "https://www.bigbang.rs/") || g.Parent != "" || g.ID != 0 {
			t.Errorf("bad group %+v", g)
		}
		if len(g.Children) == 0 {
			t.Errorf("group %q has no children", g.Slug)
		}
		for _, c := range g.Children {
			links++
			if c.Slug == "" || c.Name == "" || c.Parent != g.Slug || strings.HasPrefix(c.Slug, "/") {
				t.Errorf("bad child %+v of %q", c, g.Slug)
			}
		}
	}
	if links != 381 {
		t.Errorf("menu links = %d, want 381 (20 groups + 361 categories)", links)
	}

	var laptop *model.Category
	for i := range groups {
		if groups[i].Slug == "laptopovi-i-tableti" {
			laptop = &groups[i]
		}
	}
	if laptop == nil || laptop.Name != "Laptopovi i tableti" || len(laptop.Children) != 6 {
		t.Fatalf("laptop group = %+v", laptop)
	}
	first := laptop.Children[0]
	if first.Slug != "laptopovi" || first.Name != "Laptopovi" || first.URL != "https://www.bigbang.rs/laptopovi" {
		t.Errorf("first child = %+v", first)
	}
	if groups[0].Slug != "televizori.-projektori.-video.-audio" {
		t.Errorf("slug with dots = %q", groups[0].Slug)
	}
}

func TestCategoryPage(t *testing.T) {
	info, err := CategoryPage(fixture(t, "category-laptopovi"))
	if err != nil {
		t.Fatal(err)
	}
	if info.CID != 2 || info.IsGroup() || info.Name != "Laptopovi" || info.PriceMin != 39000 || info.PriceMax != 900000 {
		t.Errorf("info = %+v", info)
	}
	if len(info.Facets) != 11 {
		t.Fatalf("facets = %d, want 11", len(info.Facets))
	}
	byParam := map[string]model.Facet{}
	for _, f := range info.Facets {
		byParam[f.Param] = f
		if f.Label == "" || strings.Contains(f.Label, "badge") || len(f.Options) == 0 {
			t.Errorf("bad facet %+v", f)
		}
		for _, o := range f.Options {
			if o.Value == "" || o.Label == "" {
				t.Errorf("bad option %+v in %q", o, f.Param)
			}
		}
	}
	prod := byParam["prod[]"]
	if prod.Label != "Proizvodjač" || len(prod.Options) != 11 ||
		prod.Options[0] != (model.FacetOption{Value: "4", Label: "ACER"}) {
		t.Errorf("prod facet = %+v", prod)
	}
	if pp := byParam["pp[]"]; pp.Label != "Promo ponuda" || len(pp.Options) != 3 {
		t.Errorf("pp facet = %+v", pp)
	}
	if f1 := byParam["f_1[]"]; f1.Label != "Velicina ekrana" || len(f1.Options) != 15 {
		t.Errorf("f_1 facet = %+v", f1)
	}
	if _, ok := byParam["f_475[]"]; !ok {
		t.Error("missing f_475[] (Namena)")
	}
}

func TestCategoryPageMonitori(t *testing.T) {
	info, err := CategoryPage(fixture(t, "category-monitori"))
	if err != nil {
		t.Fatal(err)
	}
	if info.CID != 22 || info.Name != "Monitori" || info.PriceMin != 5000 || info.PriceMax != 265000 || len(info.Facets) != 16 {
		t.Errorf("info = cid %d name %q price %d-%d facets %d", info.CID, info.Name, info.PriceMin, info.PriceMax, len(info.Facets))
	}
}

func TestCategoryPageGroup(t *testing.T) {
	info, err := CategoryPage(fixture(t, "group-laptopovi-i-tableti"))
	if err != nil {
		t.Fatal(err)
	}
	if info.CID != 0 || !info.IsGroup() || len(info.Facets) != 0 {
		t.Errorf("info = %+v", info)
	}
	// The children of the page, not the 361 links of the header menu.
	if len(info.Children) != 6 {
		t.Fatalf("children = %d, want 6", len(info.Children))
	}
	slugs := map[string]bool{}
	for _, c := range info.Children {
		slugs[c.Slug] = true
	}
	for _, want := range []string{"laptopovi", "tableti", "sodimm-memorije", "torbe-i-rancevi"} {
		if !slugs[want] {
			t.Errorf("missing child %q in %v", want, slugs)
		}
	}
}

func TestCategoryPageParsesAttributesNotOrder(t *testing.T) {
	const page = `<form id="filters"><input type="hidden" id="cid" value="9" name="cid">
<div class="dropdown"><button class="btn btn-filter"> Boja <span class="badge">3</span></button>
<label><input value="7" id="x" type="checkbox" name="f_12[]"><span class="opt_title"> Crna </span></label>
<label><input type="checkbox" name="other[]" value="1"><span class="opt_title">Skip</span></label>
<label><input type="checkbox" name="f_12[]" value=""><span class="opt_title">No value</span></label>
</div></form>`
	info, err := CategoryPage([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	if info.CID != 9 || len(info.Facets) != 1 {
		t.Fatalf("info = %+v", info)
	}
	f := info.Facets[0]
	if f.Param != "f_12[]" || f.Label != "Boja" || len(f.Options) != 1 || f.Options[0].Label != "Crna" || f.Options[0].Value != "7" {
		t.Errorf("facet = %+v", f)
	}
}

func TestIsFacetParam(t *testing.T) {
	for name, want := range map[string]bool{
		"prod[]": true, "pp[]": true, "f_1[]": true, "f_475[]": true,
		"f_[]": false, "f_x[]": false, "prod": false, "cid": false, "q": false, "other[]": false,
	} {
		if got := isFacetParam(name); got != want {
			t.Errorf("isFacetParam(%q) = %v", name, got)
		}
	}
}

func TestProductPage1(t *testing.T) {
	const pageURL = "https://www.bigbang.rs/laptopovi/asus-vivobook-15-x1504va_bqa4105-%28full-hd-ips.-core-5-120u.-16gb.-512gb-ssd%29-358132"
	p, err := Product(fixture(t, "product-1"), pageURL)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string][2]string{
		"sku":           {p.SKU, "358132"},
		"name":          {p.Name, "ASUS Vivobook 15 X1504VA-BQA4105 (Full HD IPS, Core 5 120U, 16GB, 512GB SSD)"},
		"brand":         {p.Brand, "ASUS"},
		"url":           {p.URL, pageURL},
		"category":      {p.Category, "laptopovi"},
		"availability":  {p.Availability, "Na stanju"},
		"condition":     {p.Condition, "Novo"},
		"quantity":      {p.Quantity, "veća od 5"},
		"return policy": {p.ReturnPolicy, "14 dana"},
		"delivery cost": {p.DeliveryCost, "490 RSD"},
	}
	for field, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", field, c[0], c[1])
		}
	}
	if !strings.HasPrefix(p.DeliveryTime, "2 - 5 radnih dana") {
		t.Errorf("delivery time = %q", p.DeliveryTime)
	}
	if p.Price != nil || p.VIPPrice != nil || p.OldPrice != nil {
		t.Errorf("prices must be nil: %+v %+v %+v", p.Price, p.VIPPrice, p.OldPrice)
	}
	if !strings.HasPrefix(p.Warranty, "Zakonska saobraznost : 2 godine") {
		t.Errorf("warranty = %q", p.Warranty)
	}
	if !strings.Contains(p.Description, "Zagarantovana sva prava") || strings.Contains(p.Description, "Veličina ekrana") {
		t.Errorf("description = %q", p.Description)
	}
	if len(p.Images) != 4 || !strings.Contains(p.Images[0], "/upload/b/358132-") {
		t.Errorf("images = %v", p.Images)
	}

	if len(p.Specs) != 13 {
		t.Fatalf("spec sections = %d, want 13", len(p.Specs))
	}
	ekran := p.Specs[0]
	if ekran.Section != "Ekran" || len(ekran.Items) != 6 ||
		ekran.Items[0] != (model.SpecItem{Key: "Veličina ekrana", Value: "15.6 inča"}) {
		t.Errorf("Ekran = %+v", ekran)
	}
	// Value with ": " keeps the rest, HTML entities are decoded.
	if it := ekran.Items[5]; it.Key != "Ostalo" || !strings.HasPrefix(it.Value, "Anti-glare, TÜV Rheinland") {
		t.Errorf("Ostalo = %+v", it)
	}
	for _, s := range p.Specs {
		if s.Section == "" || len(s.Items) == 0 {
			t.Errorf("empty section %+v", s)
		}
	}
	// A section without lines: one value, the key is the section name.
	for _, s := range p.Specs {
		if s.Section == "Graficka karta" {
			if len(s.Items) != 1 || s.Items[0] != (model.SpecItem{Key: "Graficka karta", Value: "Integrisana Intel Graphics"}) {
				t.Errorf("Graficka karta = %+v", s)
			}
		}
	}
}

func TestProductPage2(t *testing.T) {
	p, err := Product(fixture(t, "product-2"), "")
	if err != nil {
		t.Fatal(err)
	}
	if p.SKU != "333960" || !strings.HasPrefix(p.Name, "DELL Pro 15 Essential PV15250") || p.Brand != "DELL" ||
		p.Category != "laptopovi" {
		t.Errorf("product = %+v", p)
	}
	// URL from the canonical link when no page URL is given.
	if !strings.HasSuffix(p.URL, "-333960") || !strings.HasPrefix(p.URL, "https://www.bigbang.rs/laptopovi/") {
		t.Errorf("url = %q", p.URL)
	}
	// Nested <span> and <br> markup still gives "Key: Value".
	var ekran, memorija *model.SpecSection
	for i := range p.Specs {
		switch p.Specs[i].Section {
		case "Ekran":
			ekran = &p.Specs[i]
		case "Memorija":
			memorija = &p.Specs[i]
		}
	}
	if ekran == nil || ekran.Items[0] != (model.SpecItem{Key: "Veličina ekrana", Value: "15.6 inča"}) {
		t.Errorf("Ekran = %+v", ekran)
	}
	if memorija == nil {
		t.Fatal("no Memorija section")
	}
	found := false
	for _, it := range memorija.Items {
		if it.Key == "Popunjeni slotovi" && it.Value == "1" {
			found = true
		}
	}
	if !found {
		t.Errorf("Memorija = %+v", memorija)
	}
}

func TestProductMinimalAndErrors(t *testing.T) {
	p, err := Product([]byte(`<html><body><h1>x</h1></body></html>`), "https://bigbang.rs/tv/abc-12")
	if err != nil {
		t.Fatal(err)
	}
	if p.SKU != "12" || p.Category != "tv" || p.Name != "" || len(p.Specs) != 0 {
		t.Errorf("product = %+v", p)
	}
}

func TestSpecItem(t *testing.T) {
	tests := []struct {
		line   string
		single bool
		want   model.SpecItem
	}{
		{"Key: Value: more", false, model.SpecItem{Key: "Key", Value: "Value: more"}},
		{"Key:", false, model.SpecItem{Key: "Key"}},
		{"no colon", true, model.SpecItem{Key: "Sec", Value: "no colon"}},
		{"no colon", false, model.SpecItem{Value: "no colon"}},
		{"http://x.y", false, model.SpecItem{Value: "http://x.y"}},
	}
	for _, tt := range tests {
		if got := specItem("Sec", tt.line, tt.single); got != tt.want {
			t.Errorf("specItem(%q, %v) = %+v, want %+v", tt.line, tt.single, got, tt.want)
		}
	}
}

func TestTextLines(t *testing.T) {
	doc := docOf(t, `<div id="x"> a<br/>b <div>c <span>d</span></div><script>no()</script> <p>&nbsp;</p>e</div>`)
	got := textLines(doc.Find("#x"))
	want := []string{"a", "b", "c d", "e"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

func TestHelpers(t *testing.T) {
	if got := absURL(" /a/b "); got != "https://www.bigbang.rs/a/b" {
		t.Errorf("absURL = %q", got)
	}
	if got := absURL(""); got != "" {
		t.Errorf("absURL empty = %q", got)
	}
	if got := absURL("http://x/%zz"); got != "http://x/%zz" {
		t.Errorf("absURL invalid = %q", got)
	}
	if got := slugFromURL("https://www.bigbang.rs/a%28b%29/"); got != "a(b)" {
		t.Errorf("slugFromURL = %q", got)
	}
	if got := firstSegment("https://www.bigbang.rs/"); got != "" {
		t.Errorf("firstSegment root = %q", got)
	}
	if atoi(" x ") != 0 || atoi(" 12 ") != 12 {
		t.Error("atoi")
	}
}

func TestParseErrorPaths(t *testing.T) {
	// goquery rarely fails on bytes; check the nil-safe empty inputs.
	if r, err := SearchPage(nil); err != nil || len(r.Cards) != 0 || r.Pages != 0 {
		t.Errorf("empty search: %+v %v", r, err)
	}
	if g, err := Menu(nil); err != nil || len(g) != 0 {
		t.Errorf("empty menu: %+v %v", g, err)
	}
	if c, err := CategoryPage(nil); err != nil || !c.IsGroup() {
		t.Errorf("empty category: %+v %v", c, err)
	}
	if p, err := Product(nil, ""); err != nil || p.Name != "" {
		t.Errorf("empty product: %+v %v", p, err)
	}
}
