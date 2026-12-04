package parse

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/textnorm"
)

// Product parses a product page. The price is an image on the page, so Price,
// VIPPrice and OldPrice stay nil: use a SKU search to get the price.
func Product(htmlBytes []byte, pageURL string) (model.Product, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(htmlBytes))
	if err != nil {
		return model.Product{}, fmt.Errorf("parse product page: %w", err)
	}

	u := absURL(pageURL)
	if u == "" {
		if href, ok := doc.Find(SelCanonical).First().Attr("href"); ok {
			u = absURL(href)
		}
	}
	p := model.Product{
		URL:          u,
		Category:     firstSegment(u),
		Name:         collapse(doc.Find(SelProdName).First().Text()),
		Brand:        collapse(doc.Find(SelProdBrand).First().Text()),
		SKU:          productSKU(doc, u),
		Availability: collapse(doc.Find(SelProdAvailability).First().Text()),
		DeliveryCost: deliveryCost(doc),
	}

	targets := map[string]*string{
		textnorm.Fold(TextCondition):    &p.Condition,
		textnorm.Fold(TextQuantity):     &p.Quantity,
		textnorm.Fold(TextDeliveryTime): &p.DeliveryTime,
		textnorm.Fold(TextReturnRight):  &p.ReturnPolicy,
	}
	doc.Find(SelProdTableRow).Each(func(_ int, tr *goquery.Selection) {
		key := textnorm.Fold(strings.TrimSpace(strings.TrimSuffix(collapse(tr.Find("th").First().Text()), ":")))
		val := collapse(tr.Find("td").First().Text())
		if target := targets[key]; target != nil && val != "" && *target == "" {
			*target = val
		}
	})

	p.Specs = parseSpecs(doc.Find(SelProdSpecTable).First())
	p.Warranty = accordionText(doc, TextWarranty, false)
	p.Description = accordionText(doc, TextDescription, true)

	seen := map[string]bool{}
	doc.Find(SelProdImages).Each(func(_ int, a *goquery.Selection) {
		href, _ := a.Attr("href")
		if img := absURL(href); img != "" && !seen[img] {
			seen[img] = true
			p.Images = append(p.Images, img)
		}
	})
	return p, nil
}

func productSKU(doc *goquery.Document, pageURL string) string {
	sku := ""
	doc.Find(SelProdSKU).EachWithBreak(func(_ int, s *goquery.Selection) bool {
		if _, rest, ok := strings.Cut(collapse(s.Text()), TextProdSKUPrefix); ok {
			sku = strings.TrimSpace(rest)
			return false
		}
		return true
	})
	if sku == "" {
		sku = textnorm.SKUFromURL(pageURL)
	}
	return sku
}

// deliveryCost returns the cost text, for example "490 RSD", from the line
// "Troskovi dostave 490 RSD". When the prefix is missing it returns "".
func deliveryCost(doc *goquery.Document) string {
	cost := ""
	doc.Find(SelProdDeliveryCost).EachWithBreak(func(_ int, p *goquery.Selection) bool {
		text := collapse(p.Text())
		// The prefix is plain ASCII after Fold, so word count is a safe cut.
		words := strings.Fields(text)
		prefix := len(strings.Fields(TextDeliveryCost))
		if len(words) >= prefix && textnorm.Fold(strings.Join(words[:prefix], " ")) == TextDeliveryCost {
			cost = strings.Join(words[prefix:], " ")
			return false
		}
		return true
	})
	return cost
}

// accordionText returns the text of the accordion block whose title matches
// (after Fold). With prefix true the title only has to start with the text.
// The spec table is not part of the text.
func accordionText(doc *goquery.Document, title string, prefix bool) string {
	want := textnorm.Fold(title)
	out := ""
	doc.Find(SelAccordion).EachWithBreak(func(_ int, acc *goquery.Selection) bool {
		got := textnorm.Fold(collapse(acc.Find(SelAccordionTrigger).First().Text()))
		if got != want && (!prefix || !strings.HasPrefix(got, want)) {
			return true
		}
		content := acc.Find(SelAccordionContent).First().Clone()
		content.Find(SelProdSpecTable).Remove()
		out = strings.Join(textLines(content), "\n")
		return false
	})
	return out
}

// parseSpecs reads the spec table. Each row is a section (td.st) and its lines
// (td.sc). A line "Key: Value" is split on the first ": ". A line without a
// colon has the section name as key when it is the only line, else an empty key.
func parseSpecs(table *goquery.Selection) []model.SpecSection {
	var sections []model.SpecSection
	table.Find(SelProdSpecRow).Each(func(_ int, tr *goquery.Selection) {
		name := collapse(tr.Find(SelProdSpecSection).First().Text())
		lines := textLines(tr.Find(SelProdSpecContent).First())
		if name == "" || len(lines) == 0 {
			return
		}
		sec := model.SpecSection{Section: name}
		for _, line := range lines {
			sec.Items = append(sec.Items, specItem(name, line, len(lines) == 1))
		}
		sections = append(sections, sec)
	})
	return sections
}

func specItem(section, line string, single bool) model.SpecItem {
	if k, v, ok := strings.Cut(line, ": "); ok && strings.TrimSpace(k) != "" {
		return model.SpecItem{Key: strings.TrimSpace(k), Value: strings.TrimSpace(v)}
	}
	if k, ok := strings.CutSuffix(line, ":"); ok && strings.TrimSpace(k) != "" {
		return model.SpecItem{Key: strings.TrimSpace(k)}
	}
	if single {
		return model.SpecItem{Key: section, Value: line}
	}
	return model.SpecItem{Value: line}
}
