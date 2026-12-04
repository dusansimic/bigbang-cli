// Package mcpserver exposes the service as a Model Context Protocol server.
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dusansimic/bigbang-cli/internal/buildinfo"
	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/service"
)

// Name is the MCP server name. It keeps the tool names short for clients.
const Name = "bigbang"

// Instructions is sent to the client at initialization.
const Instructions = `Read-only access to bigbang.rs, a Serbian online shop for computers and electronics (laptops, monitors, graphics cards, phones, peripherals and more).
Choose the tool by the question:
- Questions about specifications (RAM, screen size, GPU, brand and price limits): call "categories" (with find) to get the category, then "facets" to read the filter labels, then "browse" with filters and a sort. This gives exact totals and sorted prices.
- Questions about a brand, model or product name (for example "iphone 17", "rtx 5070"): call "search".
- Details of one product, or a stock check: call "product". To choose between products: call "compare" (2 to 6).
Prices are in Serbian dinars (RSD). Every price has "amount" in para (an integer, RSD x 100, so 5999000 is 59.990,00 RSD) and "formatted" text. Never convert para to euros.
Text from the shop is in Serbian Latin script. Search with Latin words, without diacritics if unsure. Cyrillic input is converted.
Every tool call that is not cached sends requests to the shop at a low rate (about 1 per second). Prefer few calls, and give the user the product URL for every product you report.`

// Service is the part of service.Service that the MCP tools use.
type Service interface {
	Search(ctx context.Context, in service.SearchInput) (model.ResultPage, error)
	Categories(ctx context.Context, in service.CategoriesInput) (service.CategoriesResult, error)
	Facets(ctx context.Context, in service.FacetsInput) (model.CategoryFacets, error)
	Browse(ctx context.Context, in service.BrowseInput) (model.ResultPage, error)
	Product(ctx context.Context, in service.ProductInput) (service.ProductResult, error)
	Compare(ctx context.Context, in service.CompareInput) (service.CompareResult, error)
}

// Options configure the server. Zero values select the defaults.
type Options struct {
	Version   string // default buildinfo.Version
	Logger    *slog.Logger
	Transport mcp.Transport // default stdio
	CacheTTL  time.Duration // default 5 minutes
	CacheSize int           // default 200 entries
	Now       func() time.Time
}

// New builds the MCP server with the six tools.
func New(svc Service, opts Options) *mcp.Server {
	version := opts.Version
	if version == "" {
		version = buildinfo.Version
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: Name, Version: version}, &mcp.ServerOptions{
		Instructions: Instructions,
		Logger:       logger,
	})
	cache := newLRU(opts.CacheSize, opts.CacheTTL, opts.Now)

	addTool(srv, cache, "search", "Search products", descSearch, nil, svc.Search)
	addTool(srv, cache, "categories", "Find categories", descCategories, categoriesOutputSchema, svc.Categories)
	addTool(srv, cache, "facets", "Category filters", descFacets, facetsOutputSchema, svc.Facets)
	addTool(srv, cache, "browse", "Browse a category", descBrowse, nil, svc.Browse)
	addTool(srv, cache, "product", "Product details", descProduct, nil, svc.Product)
	addTool(srv, cache, "compare", "Compare products", descCompare, nil, svc.Compare)
	return srv
}

// Run starts the server on stdio (or Options.Transport) and returns when the
// client disconnects or ctx ends.
func Run(ctx context.Context, svc Service, opts Options) error {
	t := opts.Transport
	if t == nil {
		t = &mcp.StdioTransport{}
	}
	err := New(svc, opts).Run(ctx, t)
	if err != nil && ctx.Err() != nil {
		return nil // shutdown by signal
	}
	return err
}

// addTool registers one tool. Results are cached by tool name and input.
// outSchema replaces the inferred output schema when it is not nil.
func addTool[In, Out any](
	srv *mcp.Server,
	cache *lru,
	name, title, desc string,
	outSchema any,
	call func(ctx context.Context, in In) (Out, error),
) {
	no, yes := false, true
	tool := &mcp.Tool{
		Name:         name,
		Title:        title,
		Description:  desc,
		OutputSchema: outSchema,
		Annotations: &mcp.ToolAnnotations{
			Title:           title,
			ReadOnlyHint:    true,
			IdempotentHint:  true,
			DestructiveHint: &no,
			OpenWorldHint:   &yes,
		},
	}
	mcp.AddTool(srv, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		key, err := json.Marshal(in)
		if err != nil {
			return nil, zero, err
		}
		cacheKey := name + "\x00" + string(key)
		if v, ok := cache.Get(cacheKey); ok {
			return nil, v.(Out), nil
		}
		out, err := call(ctx, in)
		if err != nil {
			return nil, zero, toolError(err)
		}
		cache.Put(cacheKey, out)
		return nil, out, nil
	})
}

// jsonError is an error whose text is the error JSON of the CLI:
// {"error": {"code", "message", "candidates"}}.
type jsonError struct{ se *service.Error }

func (e jsonError) Error() string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(struct {
		Error *service.Error `json:"error"`
	}{e.se})
	return string(bytes.TrimSpace(buf.Bytes()))
}

// toolError converts an error of the service to the error of a tool result.
// The SDK puts it in a result with IsError set.
func toolError(err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	var se *service.Error
	if !errors.As(err, &se) {
		se = &service.Error{Code: service.CodeSiteError, Message: err.Error()}
	}
	return jsonError{se}
}
