package parse

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/textnorm"
)

// SiteOrigin is used to make relative site URLs absolute.
const SiteOrigin = "https://www.bigbang.rs"

// PageSize is the fixed number of items per page of /ajax-filter and /search.
const PageSize = 25

// collapse trims text and replaces runs of white space with one space.
func collapse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// absURL makes a site URL absolute and valid. Percent-encoding stays as sent.
func absURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	base, _ := url.Parse(SiteOrigin)
	ref, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return base.ResolveReference(ref).String()
}

// slugFromURL returns the decoded path without the leading and trailing slash.
func slugFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.Trim(u.Path, "/")
}

// firstSegment returns the first path segment of a URL.
func firstSegment(raw string) string {
	slug := slugFromURL(raw)
	seg, _, _ := strings.Cut(slug, "/")
	return seg
}

func newPrice(para int64) *model.Price {
	return &model.Price{Amount: para, Formatted: textnorm.FormatPrice(para)}
}

// priceText returns the text of a price element. The <sup> element holds para,
// so it is written after a comma: "59.990<sup>00</sup>" becomes "59.990,00".
func priceText(sel *goquery.Selection) string {
	var b strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.TextNode:
				b.WriteString(c.Data)
			case c.Type == html.ElementNode && c.Data == SelPriceSup:
				frac := strings.Join(strings.Fields(textOf(c)), "")
				if frac != "" {
					b.WriteString("," + frac)
				}
			case c.Type == html.ElementNode:
				walk(c)
			}
		}
	}
	for _, n := range sel.Nodes {
		walk(n)
	}
	return b.String()
}

func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// parsePriceSel parses a price element. It returns nil when it has no number.
func parsePriceSel(sel *goquery.Selection) *model.Price {
	para, err := textnorm.ParsePrice(priceText(sel))
	if err != nil {
		return nil
	}
	return newPrice(para)
}

// blockTags start a new line in textLines.
var blockTags = map[string]bool{
	"div": true, "p": true, "br": true, "li": true, "tr": true, "td": true,
	"th": true, "table": true, "ul": true, "ol": true, "h1": true, "h2": true,
	"h3": true, "h4": true, "h5": true, "h6": true,
}

// textLines returns the visible text of the nodes split in lines. A line
// ends at a block element or a <br>. Scripts and styles are skipped. Each
// line has collapsed spaces, and empty lines are dropped.
func textLines(sel *goquery.Selection) []string {
	var lines []string
	var cur strings.Builder
	flush := func() {
		if l := collapse(cur.String()); l != "" {
			lines = append(lines, l)
		}
		cur.Reset()
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			cur.WriteString(n.Data)
		case html.ElementNode:
			if n.Data == "script" || n.Data == "style" {
				return
			}
			block := blockTags[n.Data]
			if block {
				flush()
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			if block {
				flush()
			}
		}
	}
	for _, n := range sel.Nodes {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	flush()
	return lines
}

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

// maxPageParam returns the largest page= value of the hrefs of links.
func maxPageParam(links *goquery.Selection) int {
	best := 0
	links.Each(func(_ int, a *goquery.Selection) {
		href, _ := a.Attr("href")
		u, err := url.Parse(strings.TrimSpace(href))
		if err != nil {
			return
		}
		best = max(best, atoi(u.Query().Get(QueryParamPage)))
	})
	return best
}
