// Package model holds the plain data types shared by all layers of bigbang.
package model

import "time"

// Price is money in para (RSD x 100). Never use floats for money.
type Price struct {
	Amount    int64  `json:"amount"`    // 5999000 = 59.990,00 RSD
	Formatted string `json:"formatted"` // "59.990,00 RSD"
}

// Card is one item in a result list.
type Card struct {
	SKU      string   `json:"sku"`
	Name     string   `json:"name"`
	URL      string   `json:"url"`
	Category string   `json:"category"` // first path segment of URL, for example "laptopovi"
	Price    *Price   `json:"price"`
	VIPPrice *Price   `json:"vip_price,omitempty"`
	OldPrice *Price   `json:"old_price,omitempty"`
	Badges   []string `json:"badges,omitempty"`
	Summary  string   `json:"summary,omitempty"`
	Image    string   `json:"image,omitempty"`
}

// ResultPage is one page of search or browse results.
type ResultPage struct {
	Source  string   `json:"source"` // "search" or "browse"
	Query   any      `json:"query"`  // echo of the input
	Total   *int     `json:"total,omitempty"`
	Page    int      `json:"page"`
	Pages   int      `json:"pages"`
	HasMore bool     `json:"has_more"`
	Items   []Card   `json:"items"`
	Hints   []string `json:"hints,omitempty"`
}

// Category is a node of the category tree. ID 0 means a group or an unknown id.
type Category struct {
	Slug     string     `json:"slug"`
	Name     string     `json:"name"`
	URL      string     `json:"url"`
	Parent   string     `json:"parent,omitempty"` // slug of the parent group
	ID       int        `json:"id,omitempty"`
	Children []Category `json:"children,omitempty"`
}

// FacetOption is one choice of a facet.
type FacetOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Facet is one filter group of a category.
type Facet struct {
	Param   string        `json:"param"` // "prod[]", "f_1[]", "pp[]"
	Label   string        `json:"label"`
	Options []FacetOption `json:"options"`
}

// CategoryFacets is the filter description of one category.
type CategoryFacets struct {
	Category  Category  `json:"category"`
	PriceMin  int       `json:"price_min"`
	PriceMax  int       `json:"price_max"`
	Facets    []Facet   `json:"facets"`
	FetchedAt time.Time `json:"fetched_at"`
}

// SpecItem is one "Key: Value" line of a specification section.
type SpecItem struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// SpecSection is one group of specification lines, for example "Ekran".
type SpecSection struct {
	Section string     `json:"section"`
	Items   []SpecItem `json:"items"`
}

// Product holds the data of one product page.
type Product struct {
	SKU          string        `json:"sku"`
	Name         string        `json:"name"`
	Brand        string        `json:"brand,omitempty"`
	URL          string        `json:"url"`
	Category     string        `json:"category"`
	Price        *Price        `json:"price"`
	VIPPrice     *Price        `json:"vip_price,omitempty"`
	OldPrice     *Price        `json:"old_price,omitempty"`
	Availability string        `json:"availability,omitempty"`
	Condition    string        `json:"condition,omitempty"`
	Quantity     string        `json:"quantity,omitempty"`
	DeliveryTime string        `json:"delivery_time,omitempty"`
	ReturnPolicy string        `json:"return_policy,omitempty"`
	DeliveryCost string        `json:"delivery_cost,omitempty"`
	Warranty     string        `json:"warranty,omitempty"`
	Specs        []SpecSection `json:"specs,omitempty"`
	Description  string        `json:"description,omitempty"`
	Images       []string      `json:"images,omitempty"`
}
