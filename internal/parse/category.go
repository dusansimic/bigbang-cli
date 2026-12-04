package parse

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"

	"github.com/dusansimic/bigbang-cli/internal/model"
)

// CategoryInfo is a parsed category page. CID is 0 for a group page. A group
// page has no filters, but lists its child categories.
type CategoryInfo struct {
	CID      int
	Name     string
	PriceMin int
	PriceMax int
	Facets   []model.Facet
	Children []model.Category
}

// IsGroup reports whether the page is a group page (no category id).
func (c CategoryInfo) IsGroup() bool { return c.CID == 0 }

// CategoryPage parses a category or group page.
func CategoryPage(htmlBytes []byte) (CategoryInfo, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(htmlBytes))
	if err != nil {
		return CategoryInfo{}, fmt.Errorf("parse category page: %w", err)
	}
	info := CategoryInfo{Facets: []model.Facet{}}
	if v, ok := doc.Find(SelCID).First().Attr("value"); ok {
		info.CID = atoi(v)
	}
	info.Name = collapse(doc.Find(SelCategoryTitle).First().Text())

	if info.CID == 0 {
		doc.Find(SelMenuChild).Each(func(_ int, a *goquery.Selection) {
			if a.ParentsFiltered(SelMenuRoot).Length() > 0 {
				return
			}
			if c, ok := categoryFromLink(a, ""); ok {
				info.Children = append(info.Children, c)
			}
		})
		return info, nil
	}

	form := doc.Find(SelFilterForm).First()
	if v, ok := form.Find(SelPriceFrom).First().Attr("value"); ok {
		info.PriceMin = atoi(v)
	}
	if v, ok := form.Find(SelPriceTo).First().Attr("value"); ok {
		info.PriceMax = atoi(v)
	}
	form.Find(SelFilterGroup).Each(func(_ int, group *goquery.Selection) {
		info.Facets = append(info.Facets, parseFacets(group)...)
	})
	return info, nil
}

// isFacetParam reports whether an input name is a facet filter parameter.
func isFacetParam(name string) bool {
	if !strings.HasSuffix(name, "[]") {
		return false
	}
	base := strings.TrimSuffix(name, "[]")
	if base == "prod" || base == "pp" {
		return true
	}
	rest, ok := strings.CutPrefix(base, "f_")
	return ok && atoi(rest) > 0
}

func parseFacets(group *goquery.Selection) []model.Facet {
	label := buttonLabel(group.Find(SelFilterButton).First())
	var facets []model.Facet
	index := map[string]int{}
	group.Find(SelFilterInput).Each(func(_ int, in *goquery.Selection) {
		name, _ := in.Attr("name")
		if !isFacetParam(name) {
			return
		}
		value, _ := in.Attr("value")
		optLabel := collapse(in.Closest("label").Find(SelFilterOption).First().Text())
		if value == "" || optLabel == "" {
			return
		}
		i, ok := index[name]
		if !ok {
			i = len(facets)
			index[name] = i
			facets = append(facets, model.Facet{Param: name, Label: label})
		}
		facets[i].Options = append(facets[i].Options, model.FacetOption{Value: value, Label: optLabel})
	})
	return facets
}

// buttonLabel returns the text of a filter button without its badge: only the
// text nodes that are direct children count.
func buttonLabel(btn *goquery.Selection) string {
	var b strings.Builder
	for _, n := range btn.Nodes {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode {
				b.WriteString(c.Data)
			}
		}
	}
	return collapse(b.String())
}
