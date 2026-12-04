package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"unicode/utf8"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/service"
)

const (
	nameWidth = 70
	cellWidth = 40
	wrapWidth = 100
)

func joinArgs(args []string) string { return strings.Join(args, " ") }

// truncate cuts s to n runes and ends it with an ellipsis if it was longer.
func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

func priceText(p *model.Price) string {
	if p == nil {
		return "-"
	}
	return p.Formatted
}

func newTab(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 8, 2, ' ', 0)
}

func writeHints(w io.Writer, hints []string) {
	for _, h := range hints {
		fmt.Fprintf(w, "hint: %s\n", h)
	}
}

func writeResultPageText(w io.Writer, p model.ResultPage) error {
	tw := newTab(w)
	fmt.Fprintln(tw, "SKU\tPRICE\tNAME\tBADGES")
	for _, c := range p.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", c.SKU, priceText(c.Price), truncate(c.Name, nameWidth), strings.Join(c.Badges, ","))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	foot := fmt.Sprintf("%d items, page %d of %d", len(p.Items), p.Page, p.Pages)
	if p.Total != nil {
		foot += fmt.Sprintf(", total %d", *p.Total)
	}
	if p.HasMore {
		foot += fmt.Sprintf(", more: --page %d", p.Page+1)
	}
	fmt.Fprintln(w, foot)
	writeHints(w, p.Hints)
	return nil
}

func writeCategoriesText(w io.Writer, r service.CategoriesResult) error {
	tw := newTab(w)
	var walk func(cats []model.Category, depth int)
	walk = func(cats []model.Category, depth int) {
		for _, c := range cats {
			name := c.Name
			if len(c.Children) > 0 {
				name += " [group]"
			}
			fmt.Fprintf(tw, "%s%s\t%s\n", strings.Repeat("  ", depth), c.Slug, name)
			walk(c.Children, depth+1)
		}
	}
	walk(r.Categories, 0)
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(w, "%d categories\n", r.Count)
	writeHints(w, r.Hints)
	return nil
}

func writeFacetsText(w io.Writer, f model.CategoryFacets) error {
	fmt.Fprintf(w, "%s (%s)\n", f.Category.Name, f.Category.Slug)
	fmt.Fprintf(w, "price: %d - %d RSD\n", f.PriceMin, f.PriceMax)
	for _, fc := range f.Facets {
		fmt.Fprintf(w, "\n%s [%s]\n", fc.Label, fc.Param)
		labels := make([]string, len(fc.Options))
		for i, o := range fc.Options {
			labels[i] = o.Label
		}
		writeWrapped(w, "  ", labels)
	}
	return nil
}

// writeWrapped prints items separated by commas, wrapped at wrapWidth.
func writeWrapped(w io.Writer, indent string, items []string) {
	line := indent
	for i, it := range items {
		part := it
		if i < len(items)-1 {
			part += ","
		}
		if utf8.RuneCountInString(line)+utf8.RuneCountInString(part) > wrapWidth && strings.TrimSpace(line) != "" {
			fmt.Fprintln(w, strings.TrimRight(line, " "))
			line = indent
		}
		line += part + " "
	}
	if strings.TrimSpace(line) != "" {
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
}

func writeProductText(w io.Writer, p service.ProductResult) error {
	tw := newTab(w)
	row := func(k, v string) {
		if v != "" {
			fmt.Fprintf(tw, "%s\t%s\n", k, v)
		}
	}
	row("SKU", p.SKU)
	row("Name", p.Name)
	row("Brand", p.Brand)
	row("Category", p.Category)
	if p.Price != nil {
		row("Price", p.Price.Formatted)
	}
	if p.VIPPrice != nil {
		row("VIP price", p.VIPPrice.Formatted)
	}
	if p.OldPrice != nil {
		row("Old price", p.OldPrice.Formatted)
	}
	row("Availability", p.Availability)
	row("Condition", p.Condition)
	row("Quantity", p.Quantity)
	row("Delivery time", p.DeliveryTime)
	row("Delivery cost", p.DeliveryCost)
	row("Warranty", p.Warranty)
	row("Return policy", p.ReturnPolicy)
	row("URL", p.URL)
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, sec := range p.Specs {
		fmt.Fprintf(w, "\n%s\n", sec.Section)
		st := newTab(w)
		for _, it := range sec.Items {
			fmt.Fprintf(st, "  %s\t%s\n", it.Key, it.Value)
		}
		if err := st.Flush(); err != nil {
			return err
		}
	}
	writeHints(w, p.Hints)
	return nil
}

func writeCompareText(w io.Writer, r service.CompareResult) error {
	for i, p := range r.Products {
		fmt.Fprintf(w, "[%d] %s  %s  %s\n", i+1, p.SKU, priceText(p.Price), truncate(p.Name, nameWidth))
	}
	fmt.Fprintln(w)
	tw := newTab(w)
	head := []string{"", "SPEC"}
	for i := range r.Products {
		head = append(head, fmt.Sprintf("[%d]", i+1))
	}
	fmt.Fprintln(tw, strings.Join(head, "\t"))
	for _, row := range r.Rows {
		mark := ""
		if row.Differs {
			mark = "*"
		}
		label := row.Key
		if row.Section != "" {
			label = row.Section + ": " + row.Key
		}
		cells := []string{mark, truncate(label, cellWidth)}
		for _, v := range row.Values {
			if v == "" {
				v = "-"
			}
			cells = append(cells, truncate(v, cellWidth))
		}
		fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(w, "* = values differ")
	writeHints(w, r.Hints)
	return nil
}
