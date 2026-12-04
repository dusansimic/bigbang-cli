package service

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/site"
	"github.com/dusansimic/bigbang-cli/internal/textnorm"
)

const (
	maxListedOptions = 30
	fuzzyUnique      = 0.7
	fuzzyMargin      = 0.1
)

// BrowseInput is the input of Browse.
type BrowseInput struct {
	Category string   `json:"category" jsonschema:"Category slug (laptopovi), full bigbang.rs URL, or name (Graficke kartice). Groups are not allowed: use a child category."`
	Filters  []string `json:"filters,omitempty" jsonschema:"Filters as 'Group=Option' using labels from facets, for example 'Proizvodjač=ACER' or 'Veličina ekrana=15.6 inča'. Raw form 'f_1=3085' or 'prod[]=4' also works. Same group = OR, different groups = AND."`
	MinPrice int      `json:"min_price,omitempty" jsonschema:"Lowest price in RSD (whole dinars), inclusive."`
	MaxPrice int      `json:"max_price,omitempty" jsonschema:"Highest price in RSD (whole dinars), inclusive."`
	Sort     string   `json:"sort,omitempty" jsonschema:"Sort order: price-asc, price-desc, new, name or default."`
	Page     int      `json:"page,omitempty" jsonschema:"Page number, from 1. Default 1. A page has 25 items."`
	Limit    int      `json:"limit,omitempty" jsonschema:"Number of items to return. Default 25. Values above 25 fetch more pages (maximum 100 items)."`
}

// BrowseQuery is the echo of a resolved browse request, in ResultPage.Query.
type BrowseQuery struct {
	Category string     `json:"category"`
	Filters  url.Values `json:"filters,omitempty"` // resolved raw parameters
	MinPrice int        `json:"min_price,omitempty"`
	MaxPrice int        `json:"max_price,omitempty"`
	Sort     string     `json:"sort"`
	Page     int        `json:"page"`
	Limit    int        `json:"limit"`
}

var sortNames = map[string]string{
	"":           site.DefaultSort,
	"default":    site.DefaultSort,
	"price-asc":  "priceAsc",
	"priceasc":   "priceAsc",
	"price-desc": "priceDesc",
	"pricedesc":  "priceDesc",
	"new":        "new",
	"name":       "name",
}

var rawFilter = regexp.MustCompile(`^(prod|pp|f_\d+)(\[\])?=(\d+)$`)

// Browse lists the products of a category with filters, price range and sort.
func (s *Service) Browse(ctx context.Context, in BrowseInput) (model.ResultPage, error) {
	sortBy, ok := sortNames[strings.ToLower(strings.TrimSpace(in.Sort))]
	if !ok {
		return model.ResultPage{}, invalid("unknown sort %q (use price-asc, price-desc, new, name, default)", in.Sort)
	}
	if in.MinPrice < 0 || in.MaxPrice < 0 || in.Page < 0 {
		return model.ResultPage{}, invalid("min_price, max_price and page must not be negative")
	}
	if in.MaxPrice > 0 && in.MinPrice > in.MaxPrice {
		return model.ResultPage{}, invalid("min_price %d is above max_price %d", in.MinPrice, in.MaxPrice)
	}
	limit, pages, limitHint, err := clampLimit(in.Limit)
	if err != nil {
		return model.ResultPage{}, err
	}
	cat, err := s.resolveLeaf(ctx, in.Category)
	if err != nil {
		return model.ResultPage{}, err
	}
	facets, err := s.cat.Facets(ctx, cat.Slug)
	if err != nil {
		return model.ResultPage{}, ToError(err)
	}
	filters, byLabel, err := resolveFilters(facets, in.Filters)
	if err != nil {
		return model.ResultPage{}, err
	}

	page := max(in.Page, 1)
	var hints []string
	if limitHint != "" {
		hints = append(hints, limitHint)
	}
	run := func(f model.CategoryFacets, filters url.Values) (site.FilterResult, error) {
		return s.site.Filter(ctx, site.FilterQuery{
			CID: f.Category.ID, Sort: sortBy, Filters: filters,
			PriceFrom: in.MinPrice, PriceTo: in.MaxPrice, Page: page,
		})
	}
	first, err := run(facets, filters)
	if err != nil {
		return model.ResultPage{}, ToError(err)
	}
	if first.Response.Total == 0 && byLabel {
		// The cached facet values can be stale. Refresh once and try again.
		if err := s.cat.Invalidate(cat.Slug); err != nil {
			return model.ResultPage{}, ToError(err)
		}
		fresh, err := s.cat.Facets(ctx, cat.Slug)
		if err != nil {
			return model.ResultPage{}, ToError(err)
		}
		newFilters, _, err := resolveFilters(fresh, in.Filters)
		if err != nil {
			return model.ResultPage{}, err
		}
		if fresh.Category.ID != facets.Category.ID || !equalValues(filters, newFilters) {
			facets, filters = fresh, newFilters
			hints = append(hints, "category facets were stale; refreshed them and ran the query again")
			if first, err = run(facets, filters); err != nil {
				return model.ResultPage{}, ToError(err)
			}
		}
	}

	last := first.Response
	cards := slices.Clone(last.Cards)
	for n := 1; n < pages && last.HasMore; n++ {
		next, err := s.site.Filter(ctx, site.FilterQuery{
			CID: facets.Category.ID, Sort: sortBy, Filters: filters,
			PriceFrom: in.MinPrice, PriceTo: in.MaxPrice, Page: page + n,
		})
		if err != nil {
			return model.ResultPage{}, ToError(err)
		}
		last = next.Response
		cards = append(cards, last.Cards...)
	}
	truncated := len(cards) > limit
	if truncated {
		cards = cards[:limit]
	}
	total := first.Response.Total
	res := model.ResultPage{
		Source: "browse",
		Query: BrowseQuery{
			Category: cat.Slug, Filters: filters, MinPrice: in.MinPrice, MaxPrice: in.MaxPrice,
			Sort: sortLabel(sortBy), Page: page, Limit: limit,
		},
		Total:   &total,
		Page:    page,
		Pages:   first.Response.Pages,
		HasMore: last.HasMore || truncated,
		Items:   append([]model.Card{}, cards...),
		Hints:   hints,
	}
	return res, nil
}

func sortLabel(s string) string {
	switch s {
	case "priceAsc":
		return "price-asc"
	case "priceDesc":
		return "price-desc"
	}
	return s
}

func equalValues(a, b url.Values) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || !slices.Equal(av, bv) {
			return false
		}
	}
	return true
}

// resolveFilters turns filter strings into site parameters. byLabel reports
// whether at least one filter was resolved from labels.
func resolveFilters(f model.CategoryFacets, specs []string) (url.Values, bool, error) {
	out := url.Values{}
	byLabel := false
	add := func(param, value string) {
		if !slices.Contains(out[param], value) {
			out.Add(param, value)
		}
	}
	for _, spec := range specs {
		spec = strings.TrimSpace(spec)
		if m := rawFilter.FindStringSubmatch(spec); m != nil {
			add(m[1]+"[]", m[3])
			continue
		}
		groupLabel, optLabel, ok := strings.Cut(spec, "=")
		groupLabel, optLabel = strings.TrimSpace(groupLabel), strings.TrimSpace(optLabel)
		if !ok || groupLabel == "" || optLabel == "" {
			return nil, false, invalid("filter %q must look like Group=Option or f_1=3085", spec)
		}
		facet, opt, err := resolveFilter(f, groupLabel, optLabel)
		if err != nil {
			return nil, false, err
		}
		add(facet.Param, opt.Value)
		byLabel = true
	}
	if len(out) == 0 {
		return nil, byLabel, nil
	}
	return out, byLabel, nil
}

func squash(s string) string {
	return strings.Join(strings.Fields(textnorm.Fold(textnorm.Transliterate(s))), "")
}

type labelHit struct {
	score float64
	idx   int
}

// pickLabel finds the best match of a query in labels. Exact matches (ignoring
// case, diacritics and spaces) win. Then the fuzzy score decides. It returns
// the indexes of all tied top matches when there is no clear winner.
func pickLabel(query string, labels []string) (best int, ties []int) {
	q := squash(query)
	var exact []int
	for i, l := range labels {
		if squash(l) == q {
			exact = append(exact, i)
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	if len(exact) > 1 {
		return -1, exact
	}
	var hits []labelHit
	for i, l := range labels {
		if sc := textnorm.MatchScore(query, l); sc > 0 {
			hits = append(hits, labelHit{sc, i})
		}
	}
	if len(hits) == 0 {
		return -1, nil
	}
	slices.SortStableFunc(hits, func(a, b labelHit) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return 0
	})
	if hits[0].score >= fuzzyUnique && (len(hits) == 1 || hits[0].score-hits[1].score >= fuzzyMargin) {
		return hits[0].idx, nil
	}
	for _, h := range hits[:min(len(hits), 8)] {
		ties = append(ties, h.idx)
	}
	return -1, ties
}

func resolveFilter(f model.CategoryFacets, groupLabel, optLabel string) (model.Facet, model.FacetOption, error) {
	labels := make([]string, len(f.Facets))
	for i, fc := range f.Facets {
		labels[i] = fc.Label
	}
	// Facets with the same label (exact) are all candidates for the option.
	g := squash(groupLabel)
	var cands []int
	for i, l := range labels {
		if squash(l) == g {
			cands = append(cands, i)
		}
	}
	if len(cands) == 0 {
		idx, ties := pickLabel(groupLabel, labels)
		switch {
		case idx >= 0:
			cands = []int{idx}
		case len(ties) > 1:
			return model.Facet{}, model.FacetOption{}, &Error{
				Code:       CodeAmbiguous,
				Message:    fmt.Sprintf("filter group %q is ambiguous; candidates: %s", groupLabel, joinQuoted(pick(labels, ties), maxListedOptions)),
				Candidates: pick(labels, ties),
			}
		default:
			return model.Facet{}, model.FacetOption{}, invalid("unknown filter group %q for %s; valid groups: %s",
				groupLabel, f.Category.Slug, joinQuoted(uniqueStrings(labels), maxListedOptions))
		}
	}
	var allOpts []string
	for _, ci := range cands {
		fc := f.Facets[ci]
		opts := make([]string, len(fc.Options))
		for i, o := range fc.Options {
			opts[i] = o.Label
		}
		allOpts = append(allOpts, opts...)
		idx, ties := pickLabel(optLabel, opts)
		switch {
		case idx >= 0:
			return fc, fc.Options[idx], nil
		case len(ties) > 1:
			c := pick(opts, ties)
			return model.Facet{}, model.FacetOption{}, &Error{
				Code:       CodeAmbiguous,
				Message:    fmt.Sprintf("filter option %q in group %q is ambiguous; candidates: %s", optLabel, fc.Label, joinQuoted(c, maxListedOptions)),
				Candidates: c,
			}
		}
	}
	return model.Facet{}, model.FacetOption{}, invalid("unknown option %q in filter group %q; valid options: %s",
		optLabel, f.Facets[cands[0]].Label, joinQuoted(allOpts, maxListedOptions))
}

func pick(labels []string, idx []int) []string {
	out := make([]string, len(idx))
	for i, j := range idx {
		out[i] = labels[j]
	}
	return out
}

func uniqueStrings(s []string) []string {
	var out []string
	for _, v := range s {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
