//go:build live

package site_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/dusansimic/bigbang-cli/internal/catalog"
	"github.com/dusansimic/bigbang-cli/internal/client"
	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/service"
	"github.com/dusansimic/bigbang-cli/internal/site"
)

// TestLiveContract checks that the real pages of bigbang.rs still match the
// selectors. It sends about 10 requests at 0.5 requests per second.
func TestLiveContract(t *testing.T) {
	rps := 0.5
	if v, err := strconv.ParseFloat(os.Getenv("BIGBANG_RPS"), 64); err == nil && v > 0 {
		rps = v
	}
	c, err := client.New(client.Options{RPS: rps})
	if err != nil {
		t.Fatal(err)
	}
	s := site.New(c)
	cat, err := catalog.New(s, catalog.Options{Dir: filepath.Join(t.TempDir(), "cache")})
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(s, cat)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	t.Run("home menu", func(t *testing.T) {
		tree, err := cat.Categories(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(catalog.Flatten(tree)); n < 300 {
			t.Errorf("menu has %d links, want at least 300", n)
		}
	})

	t.Run("category facets", func(t *testing.T) {
		f, err := svc.Facets(ctx, service.FacetsInput{Category: "laptopovi"})
		if err != nil {
			t.Fatal(err)
		}
		if f.Category.ID == 0 || len(f.Facets) < 5 || f.PriceMax <= f.PriceMin {
			t.Errorf("category id = %d, facets = %d, price %d-%d", f.Category.ID, len(f.Facets), f.PriceMin, f.PriceMax)
		}
	})

	t.Run("browse sorted", func(t *testing.T) {
		for _, tc := range []struct {
			sort string
			desc bool
		}{{"price-asc", false}, {"price-desc", true}} {
			page, err := svc.Browse(ctx, service.BrowseInput{Category: "laptopovi", Sort: tc.sort})
			if err != nil {
				t.Fatal(err)
			}
			if page.Total == nil || *page.Total <= 0 || len(page.Items) == 0 {
				t.Fatalf("%s: total = %v, items = %d", tc.sort, page.Total, len(page.Items))
			}
			if !sortedPrices(page.Items, tc.desc) {
				t.Errorf("%s: prices are not sorted", tc.sort)
			}
		}
	})

	t.Run("browse brand filter", func(t *testing.T) {
		page, err := svc.Browse(ctx, service.BrowseInput{
			Category: "laptopovi", Filters: []string{"Proizvodjač=ASUS"}, Sort: "price-asc",
		})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total == nil || *page.Total <= 0 || !sortedPrices(page.Items, false) {
			t.Errorf("total = %v, sorted = %v", page.Total, sortedPrices(page.Items, false))
		}
	})

	var firstURL string
	t.Run("search", func(t *testing.T) {
		page, err := svc.Search(ctx, service.SearchInput{Query: "iphone"})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) == 0 {
			t.Fatal("search for iphone found nothing")
		}
		for _, it := range page.Items {
			if it.SKU == "" || it.Name == "" || it.Price == nil {
				t.Fatalf("incomplete card: %+v", it)
			}
		}
		firstURL = page.Items[0].URL
	})

	t.Run("product", func(t *testing.T) {
		if firstURL == "" {
			t.Skip("search failed")
		}
		p, err := svc.Product(ctx, service.ProductInput{Ref: firstURL})
		if err != nil {
			t.Fatal(err)
		}
		if p.SKU == "" || p.Name == "" || len(p.Specs) == 0 {
			t.Errorf("product = sku %q, name %q, %d spec sections", p.SKU, p.Name, len(p.Specs))
		}
		// The price comes from the SKU search.
		if p.Price == nil || p.Price.Amount <= 0 {
			t.Errorf("no price for SKU %s (hints %v)", p.SKU, p.Hints)
		}
	})
}

func sortedPrices(items []model.Card, desc bool) bool {
	for i, it := range items {
		if it.Price == nil {
			return false
		}
		if i == 0 {
			continue
		}
		prev := items[i-1].Price.Amount
		if (!desc && prev > it.Price.Amount) || (desc && prev < it.Price.Amount) {
			return false
		}
	}
	return len(items) > 0
}
