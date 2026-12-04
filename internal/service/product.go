package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/textnorm"
)

var skuPattern = regexp.MustCompile(`^\d+$`)

// ProductInput is the input of Product.
type ProductInput struct {
	Ref     string `json:"ref" jsonschema:"Product SKU (digits, for example 358132) or bigbang.rs product URL."`
	NoPrice bool   `json:"no_price,omitempty" jsonschema:"Skip the extra price request. The price fields stay empty."`
}

// ProductResult is the output of Product: the product and hints.
type ProductResult struct {
	model.Product
	Hints []string `json:"hints,omitempty"`
}

// parseRef splits a product reference into a SKU or a URL.
func parseRef(ref string) (sku, url string, err error) {
	ref = strings.TrimSpace(ref)
	switch {
	case ref == "":
		return "", "", invalid("product reference is empty")
	case skuPattern.MatchString(ref):
		return ref, "", nil
	case strings.Contains(ref, "/"):
		sku = textnorm.SKUFromURL(ref)
		if sku == "" {
			return "", "", invalid("no SKU at the end of URL %q", ref)
		}
		return sku, ref, nil
	}
	return "", "", invalid("product reference %q is neither a SKU nor a URL", ref)
}

// findCard searches by SKU and returns the card with the same SKU.
func (s *Service) findCard(ctx context.Context, sku string) (*model.Card, error) {
	res, err := s.site.Search(ctx, sku, 1)
	if err != nil {
		return nil, ToError(err)
	}
	for i := range res.Page.Cards {
		if res.Page.Cards[i].SKU == sku {
			return &res.Page.Cards[i], nil
		}
	}
	return nil, nil //nolint:nilnil // nil card means "no card with this SKU"
}

// Product returns the product page data. The price comes from a SKU search
// card, because the product page shows the price only as an image.
func (s *Service) Product(ctx context.Context, in ProductInput) (ProductResult, error) {
	sku, url, err := parseRef(in.Ref)
	if err != nil {
		return ProductResult{}, err
	}
	var card *model.Card
	if url == "" || !in.NoPrice {
		if card, err = s.findCard(ctx, sku); err != nil {
			return ProductResult{}, err
		}
	}
	if url == "" {
		if card == nil {
			return ProductResult{}, &Error{Code: CodeNotFound, Message: "no product with SKU " + sku + " found"}
		}
		url = card.URL
	}
	page, err := s.site.Product(ctx, url)
	if err != nil {
		return ProductResult{}, ToError(err)
	}
	res := ProductResult{Product: page.Product}
	if res.SKU == "" {
		res.SKU = sku
	}
	switch {
	case in.NoPrice:
		res.Hints = append(res.Hints, "price skipped (no_price)")
	case card == nil:
		res.Hints = append(res.Hints, "price not found: SKU search has no card with SKU "+sku+"; see the product URL")
	default:
		res.Price, res.VIPPrice, res.OldPrice = card.Price, card.VIPPrice, card.OldPrice
	}
	return res, nil
}

// CompareInput is the input of Compare.
type CompareInput struct {
	Refs []string `json:"refs" jsonschema:"2 to 6 product SKUs or bigbang.rs product URLs."`
}

// CompareItem names one compared product. Values of every row follow the same
// order as Products.
type CompareItem struct {
	SKU      string       `json:"sku"`
	Name     string       `json:"name"`
	URL      string       `json:"url"`
	Price    *model.Price `json:"price"`
	VIPPrice *model.Price `json:"vip_price,omitempty"`
}

// CompareRow is one aligned line: a value for each product.
type CompareRow struct {
	Section string   `json:"section"`
	Key     string   `json:"key"`
	Values  []string `json:"values"`
	Differs bool     `json:"differs"`
}

// CompareResult is the output of Compare.
type CompareResult struct {
	Products []CompareItem `json:"products"`
	Rows     []CompareRow  `json:"rows"`
	Hints    []string      `json:"hints,omitempty"`
}

// Compare fetches 2 to 6 products and aligns their specs by section and key.
// The first rows are name, brand, price and availability.
func (s *Service) Compare(ctx context.Context, in CompareInput) (CompareResult, error) {
	if n := len(in.Refs); n < MinCompare || n > MaxCompare {
		return CompareResult{}, invalid("compare needs %d to %d products, got %d", MinCompare, MaxCompare, n)
	}
	for _, r := range in.Refs {
		if _, _, err := parseRef(r); err != nil {
			return CompareResult{}, err
		}
	}
	products := make([]ProductResult, len(in.Refs))
	errs := make([]error, len(in.Refs))
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sem := make(chan struct{}, compareParallel)
	var wg sync.WaitGroup
	for i, ref := range in.Refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-cctx.Done():
				errs[i] = cctx.Err()
				return
			}
			products[i], errs[i] = s.Product(cctx, ProductInput{Ref: ref})
			if errs[i] != nil {
				cancel()
			}
		}()
	}
	wg.Wait()
	if err := firstError(ctx, errs); err != nil {
		return CompareResult{}, err
	}

	res := CompareResult{Products: make([]CompareItem, len(products))}
	for i, p := range products {
		res.Products[i] = CompareItem{SKU: p.SKU, Name: p.Name, URL: p.URL, Price: p.Price, VIPPrice: p.VIPPrice}
		for _, h := range p.Hints {
			res.Hints = append(res.Hints, p.SKU+": "+h)
		}
	}
	res.Rows = compareRows(products)
	return res, nil
}

// firstError returns the first real error. A cancel of the sibling requests
// is not the cause, so errors from the caller context come last.
func firstError(ctx context.Context, errs []error) error {
	if err := ctx.Err(); err != nil {
		return ToError(err)
	}
	var fallback error
	for _, err := range errs {
		if err == nil {
			continue
		}
		if errors.Is(err, context.Canceled) { // our own cancel of the sibling requests
			if fallback == nil {
				fallback = err
			}
			continue
		}
		return err
	}
	return fallback
}

func compareRows(products []ProductResult) []CompareRow {
	type rowKey struct{ section, key string }
	var order []rowKey
	values := map[rowKey][]string{}
	set := func(i int, k rowKey, v string) {
		vs, ok := values[k]
		if !ok {
			vs = make([]string, len(products))
			values[k] = vs
			order = append(order, k)
		}
		if vs[i] != "" && v != "" {
			vs[i] += "; " + v
		} else if v != "" {
			vs[i] = v
		}
	}
	price := func(p *model.Price) string {
		if p == nil {
			return ""
		}
		return p.Formatted
	}
	for i, p := range products {
		set(i, rowKey{"", "name"}, p.Name)
		set(i, rowKey{"", "brand"}, p.Brand)
		set(i, rowKey{"", "price"}, price(p.Price))
		set(i, rowKey{"", "vip_price"}, price(p.VIPPrice))
		set(i, rowKey{"", "availability"}, p.Availability)
	}
	for i, p := range products {
		for _, sec := range p.Specs {
			for _, item := range sec.Items {
				set(i, rowKey{sec.Section, item.Key}, item.Value)
			}
		}
	}
	rows := make([]CompareRow, 0, len(order))
	for _, k := range order {
		vs := values[k]
		differs := false
		for _, v := range vs[1:] {
			if strings.TrimSpace(v) != strings.TrimSpace(vs[0]) {
				differs = true
			}
		}
		if k.section == "" && (k.key == "vip_price" || k.key == "brand") && allEmpty(vs) {
			continue
		}
		rows = append(rows, CompareRow{Section: k.section, Key: k.key, Values: vs, Differs: differs})
	}
	return rows
}

func allEmpty(vs []string) bool {
	for _, v := range vs {
		if v != "" {
			return false
		}
	}
	return true
}
