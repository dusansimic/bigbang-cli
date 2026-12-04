package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/dusansimic/bigbang-cli/internal/catalog"
	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/parse"
	"github.com/dusansimic/bigbang-cli/internal/textnorm"
)

const (
	maxFallbacks = 3
	// A query word must match a category name this well to give a hint.
	categoryHintScore = 0.9
	minHintTokenLen   = 4
)

// SearchInput is the input of Search.
type SearchInput struct {
	Query string `json:"query" jsonschema:"Search text: brand, model or product name, for example 'rtx 5070' or 'logitech mis'. Cyrillic is converted to Latin. Word order matters on the site."`
	Page  int    `json:"page,omitempty" jsonschema:"Page number, from 1. Default 1. A page has 25 items."`
	Limit int    `json:"limit,omitempty" jsonschema:"Number of items to return. Default 25. Values above 25 fetch more pages (maximum 100 items)."`
}

// Search runs a keyword search. With 0 hits on the first page it tries other
// forms of the query and records each try in Hints.
func (s *Service) Search(ctx context.Context, in SearchInput) (model.ResultPage, error) {
	q := textnorm.NormalizeQuery(in.Query)
	if q == "" {
		return model.ResultPage{}, invalid("query is empty")
	}
	if in.Page < 0 {
		return model.ResultPage{}, invalid("page must be 1 or more")
	}
	limit, pages, limitHint, err := clampLimit(in.Limit)
	if err != nil {
		return model.ResultPage{}, err
	}
	page := max(in.Page, 1)

	res := model.ResultPage{Source: "search", Items: []model.Card{}}
	if limitHint != "" {
		res.Hints = append(res.Hints, limitHint)
	}
	first, err := s.site.Search(ctx, q, page)
	if err != nil {
		return model.ResultPage{}, ToError(err)
	}
	pr := first.Page
	cards := slices.Clone(pr.Cards)
	usedQuery := q

	if len(cards) == 0 && page == 1 {
		var hints []string
		pr, cards, usedQuery, hints, err = s.fallbacks(ctx, q, pr)
		if err != nil {
			return model.ResultPage{}, err
		}
		res.Hints = append(res.Hints, hints...)
	}

	last := pr
	for n := 1; n < pages && last.HasMore; n++ {
		next, err := s.site.Search(ctx, usedQuery, page+n)
		if err != nil {
			return model.ResultPage{}, ToError(err)
		}
		last = next.Page
		cards = append(cards, last.Cards...)
	}

	truncated := len(cards) > limit
	if truncated {
		cards = cards[:limit]
	}
	res.Query = SearchInput{Query: q, Page: page, Limit: limit}
	res.Page = page
	res.Pages = last.Pages
	res.HasMore = last.HasMore || truncated
	res.Items = append(res.Items, cards...)
	if hint := s.categoryHint(ctx, q); hint != "" {
		res.Hints = append(res.Hints, hint)
	}
	return res, nil
}

// fallbacks tries other forms of a query that gave 0 hits.
func (s *Service) fallbacks(ctx context.Context, q string, orig parse.SearchResult) (parse.SearchResult, []model.Card, string, []string, error) {
	var hints []string
	tried := map[string]bool{strings.ToLower(q): true}
	for _, c := range fallbackQueries(q) {
		if len(tried) > maxFallbacks {
			break
		}
		key := strings.ToLower(c.query)
		if tried[key] {
			continue
		}
		tried[key] = true
		if err := ctx.Err(); err != nil {
			return orig, nil, q, hints, err
		}
		next, err := s.site.Search(ctx, c.query, 1)
		if err != nil {
			return orig, nil, q, hints, ToError(err)
		}
		if len(next.Page.Cards) > 0 {
			hints = append(hints, fmt.Sprintf("0 hits for %s; %s %s gave %d items", quote(q), c.kind, quote(c.query), len(next.Page.Cards)))
			return next.Page, slices.Clone(next.Page.Cards), c.query, hints, nil
		}
		hints = append(hints, fmt.Sprintf("tried %s %s: 0 hits", c.kind, quote(c.query)))
	}
	return orig, nil, q, hints, nil
}

type fallback struct{ kind, query string }

// fallbackQueries lists the other forms of a query, in the order to try:
// without diacritics, word tokens before model numbers, longest single token.
func fallbackQueries(q string) []fallback {
	var out []fallback
	if folded := textnorm.Fold(q); folded != strings.ToLower(q) {
		out = append(out, fallback{"query without diacritics", folded})
	}
	tokens := textnorm.Tokens(q)
	if len(tokens) > 1 {
		var words, nums []string
		for _, t := range tokens {
			if strings.ContainsFunc(t, unicode.IsDigit) {
				nums = append(nums, t)
			} else {
				words = append(words, t)
			}
		}
		out = append(out, fallback{"reordered query", strings.Join(append(words, nums...), " ")})
		longest := tokens[0]
		for _, t := range tokens[1:] {
			if len([]rune(t)) > len([]rune(longest)) {
				longest = t
			}
		}
		out = append(out, fallback{"longest word", longest})
	}
	return out
}

// categoryHint suggests a browse command when a query word names a category.
// It uses the category tree: one request on first use, then the cache.
func (s *Service) categoryHint(ctx context.Context, q string) string {
	tree, err := s.cat.Categories(ctx)
	if err != nil {
		return ""
	}
	var best model.Category
	bestScore := 0.0
	for _, tok := range textnorm.Tokens(q) {
		if len([]rune(tok)) < minHintTokenLen {
			continue
		}
		for _, c := range catalog.Flatten(tree) {
			if catalog.IsGroup(c) {
				continue
			}
			sc := textnorm.MatchScore(tok, c.Name)
			if sc < categoryHintScore {
				continue
			}
			if sc > bestScore || (sc == bestScore && len(c.Name) < len(best.Name)) {
				best, bestScore = c, sc
			}
		}
	}
	if best.Slug == "" {
		return ""
	}
	return "try: bigbang browse " + best.Slug
}
