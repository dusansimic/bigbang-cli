// Package parse turns bigbang.rs HTML and JSON into model types.
package parse

import (
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/textnorm"
)

// Cards parses all product cards inside scope. An empty scope means the whole
// document. The result is never nil.
func Cards(doc *goquery.Document, scope string) []model.Card {
	root := doc.Selection
	if scope != "" {
		root = doc.Find(scope)
	}
	cards := []model.Card{}
	root.Find(SelCard).Each(func(_ int, a *goquery.Selection) {
		cards = append(cards, parseCard(a))
	})
	return cards
}

func parseCard(a *goquery.Selection) model.Card {
	href, _ := a.Attr("href")
	u := absURL(href)

	name := collapse(a.Find(SelCardTitle).First().Text())
	if name == "" {
		title, _ := a.Attr("title")
		name = collapse(title)
	}

	card := model.Card{
		SKU:      textnorm.SKUFromURL(u),
		Name:     name,
		URL:      u,
		Category: firstSegment(u),
		Summary:  cardSummary(a),
	}
	if img, ok := a.Find(SelCardImage).First().Attr("data-lazy-load-src"); ok {
		card.Image = absURL(img)
	}
	a.Find(SelCardBadges).Each(func(_ int, img *goquery.Selection) {
		if alt, _ := img.Attr("alt"); strings.TrimSpace(alt) != "" {
			card.Badges = append(card.Badges, strings.TrimSpace(alt))
		}
	})
	card.Price, card.VIPPrice, card.OldPrice = parseCardPrices(a.Find(SelCardPrice).First())
	return card
}

func cardSummary(a *goquery.Selection) string {
	if s := collapse(a.Find(SelCardSummaryAJ).First().Text()); s != "" {
		return s
	}
	return collapse(a.Find(SelCardSummary).First().Text())
}

// parseCardPrices reads the three price variants:
//
//	A  <span>59.990<sup>00</sup> RSD</span>
//	B  A plus <span>VIP cena: 57.990<sup> 00</sup> RSD</span>
//	C  <s>64.694,00 RSD</s><span class="text-color-alert">59.990<sup>00</sup> RSD</span>
func parseCardPrices(price *goquery.Selection) (cur, vip, old *model.Price) {
	if price.Length() == 0 {
		return nil, nil, nil
	}
	if s := price.Find(SelPriceOld).First(); s.Length() > 0 {
		old = parsePriceSel(s)
	}
	price.ChildrenFiltered(SelPriceSpan).Each(func(_ int, span *goquery.Selection) {
		p := parsePriceSel(span)
		switch {
		case p == nil:
		case strings.Contains(span.Text(), TextVIP):
			if vip == nil {
				vip = p
			}
		case cur == nil || span.Is(SelPriceCurrent):
			cur = p
		}
	})
	return cur, vip, old
}
