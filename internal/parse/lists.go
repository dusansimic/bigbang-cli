package parse

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/dusansimic/bigbang-cli/internal/model"
)

// SearchResult is a parsed /search page.
type SearchResult struct {
	Cards   []model.Card
	Page    int
	Pages   int
	HasMore bool
}

// SearchPage parses a /search page. Only cards inside #products count: the
// page also has carousels with the same card markup.
func SearchPage(htmlBytes []byte) (SearchResult, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(htmlBytes))
	if err != nil {
		return SearchResult{}, fmt.Errorf("parse search page: %w", err)
	}
	res := SearchResult{Cards: Cards(doc, SelSearchProducts), Page: 1, Pages: 1}

	pag := doc.Find(SelSearchProducts).Find(SelPagination).First()
	if pag.Length() == 0 {
		pag = doc.Find(SelPagination).First()
	}
	if pag.Length() == 0 {
		if len(res.Cards) == 0 {
			res.Pages = 0
		}
		return res, nil
	}
	if n := atoi(pag.Find(SelCurrentPage).First().Text()); n > 0 {
		res.Page = n
	}
	last := maxPageParam(pag.Find(SelLastPageLink).First())
	if last == 0 {
		last = maxPageParam(pag.Find(SelPaginationLinks))
	}
	res.Pages = max(last, res.Page, 1)
	res.HasMore = res.Page < res.Pages
	return res, nil
}

// FilterResult is a parsed /ajax-filter response.
type FilterResult struct {
	Total   int
	Cards   []model.Card
	Page    int
	Pages   int
	HasMore bool
}

type filterJSON struct {
	Total          json.RawMessage `json:"total"`
	HTML           string          `json:"html"`
	PaginationHTML string          `json:"pagination_html"`
}

// FilterResponse parses the JSON of /ajax-filter. Zero results give Total 0
// and no cards.
func FilterResponse(data []byte) (FilterResult, error) {
	var raw filterJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return FilterResult{}, fmt.Errorf("parse ajax-filter json: %w", err)
	}
	total := 0
	if t := strings.Trim(strings.TrimSpace(string(raw.Total)), `"`); t != "" && t != "null" {
		n, err := strconv.Atoi(t)
		if err != nil {
			return FilterResult{}, fmt.Errorf("parse ajax-filter total %q: %w", t, err)
		}
		total = n
	}

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(raw.HTML))
	if err != nil {
		return FilterResult{}, fmt.Errorf("parse ajax-filter html: %w", err)
	}
	res := FilterResult{Total: total, Cards: Cards(doc, ""), Page: 1}

	pagDoc, err := goquery.NewDocumentFromReader(strings.NewReader(raw.PaginationHTML))
	if err != nil {
		return FilterResult{}, fmt.Errorf("parse ajax-filter pagination: %w", err)
	}
	if n := atoi(pagDoc.Find(SelCurrentPage).First().Text()); n > 0 {
		res.Page = n
	}
	pages := res.Page
	pagDoc.Find(SelAjaxPageLinks).Each(func(_ int, a *goquery.Selection) {
		v, _ := a.Attr(AttrDataPage)
		pages = max(pages, atoi(v))
	})
	if total > 0 {
		pages = max(pages, (total+PageSize-1)/PageSize)
	} else {
		pages = 0
	}
	res.Pages = pages
	res.HasMore = res.Page < res.Pages
	return res, nil
}
