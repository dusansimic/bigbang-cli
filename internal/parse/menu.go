package parse

import (
	"bytes"
	"fmt"

	"github.com/PuerkitoBio/goquery"

	"github.com/dusansimic/bigbang-cli/internal/model"
)

// Menu parses the category tree of the home page. A group is the "Prikaži
// sve" link of one menu block, and its children are the category links in the
// same block. IDs are not in the menu, so every ID is 0.
func Menu(htmlBytes []byte) ([]model.Category, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(htmlBytes))
	if err != nil {
		return nil, fmt.Errorf("parse menu: %w", err)
	}
	groups := []model.Category{}
	doc.Find(SelMenuRoot).Find(SelMenuBlock).Each(func(_ int, block *goquery.Selection) {
		link := block.Find(SelMenuShowAll).First()
		href, ok := link.Attr("href")
		if !ok {
			return
		}
		u := absURL(href)
		group := model.Category{
			Slug: slugFromURL(u),
			Name: collapse(block.Find(SelMenuGroupTitle).First().Text()),
			URL:  u,
		}
		block.Find(SelMenuChild).Each(func(_ int, a *goquery.Selection) {
			if c, ok := categoryFromLink(a, group.Slug); ok {
				group.Children = append(group.Children, c)
			}
		})
		groups = append(groups, group)
	})
	return groups, nil
}

func categoryFromLink(a *goquery.Selection, parent string) (model.Category, bool) {
	href, ok := a.Attr("href")
	if !ok {
		return model.Category{}, false
	}
	u := absURL(href)
	name := collapse(a.Find(SelMenuChildTitle).First().Text())
	if name == "" {
		if t, _ := a.Attr("title"); t != "" {
			name = collapse(t)
		}
	}
	return model.Category{Slug: slugFromURL(u), Name: name, URL: u, Parent: parent}, true
}
