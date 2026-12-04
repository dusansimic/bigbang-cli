// Package service is the one API behind the CLI and the MCP server.
package service

import (
	"context"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/site"
)

// Limits.
const (
	PageSize = 25
	// MaxPages is the most pages one call fetches.
	MaxPages = 4
	// MaxLimit is the most items one call returns.
	MaxLimit = PageSize * MaxPages
	// MaxCompare and MinCompare bound the number of products to compare.
	MaxCompare = 6
	MinCompare = 2
	// compareParallel is the number of parallel requests of Compare.
	compareParallel = 2
)

// Site is the part of site.Site that the service uses.
type Site interface {
	Search(ctx context.Context, q string, page int) (site.SearchResult, error)
	Filter(ctx context.Context, q site.FilterQuery) (site.FilterResult, error)
	Product(ctx context.Context, urlOrPath string) (site.ProductResult, error)
}

// Catalog is the part of catalog.Catalog that the service uses.
type Catalog interface {
	Categories(ctx context.Context) ([]model.Category, error)
	Resolve(ctx context.Context, arg string) (model.Category, error)
	Facets(ctx context.Context, slug string) (model.CategoryFacets, error)
	Invalidate(slug string) error
}

// Service implements all operations. It is safe for concurrent use.
type Service struct {
	site Site
	cat  Catalog
}

// New builds a Service.
func New(s Site, c Catalog) *Service { return &Service{site: s, cat: c} }

// clampLimit returns the limit to use and the number of pages to fetch.
func clampLimit(limit int) (eff, pages int, hint string, err error) {
	switch {
	case limit < 0:
		return 0, 0, "", invalid("limit must not be negative")
	case limit == 0:
		return PageSize, 1, "", nil
	case limit > MaxLimit:
		return MaxLimit, MaxPages, "limit lowered to the maximum of 100 items (4 pages)", nil
	}
	return limit, (limit + PageSize - 1) / PageSize, "", nil
}
