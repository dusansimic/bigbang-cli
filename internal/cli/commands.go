package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/dusansimic/bigbang-cli/internal/mcpserver"
	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/service"
)

// serviceCall runs one service function and prints the result as JSON or text.
func serviceCall[T any](
	cmd *cobra.Command,
	opts *GlobalOptions,
	call func(ctx context.Context, svc *service.Service) (T, error),
	text func(w io.Writer, v T) error,
) error {
	b, err := opts.newBackend()
	if err != nil {
		return err
	}
	res, err := call(cmd.Context(), b.svc)
	if err != nil {
		return err
	}
	if opts.Format == FormatText {
		return text(cmd.OutOrStdout(), res)
	}
	return writeJSON(cmd.OutOrStdout(), res)
}

func newSearchCommand(opts *GlobalOptions) *cobra.Command {
	var in service.SearchInput
	cmd := &cobra.Command{
		Use:   "search <query...>",
		Short: "Keyword search in the shop",
		Long: `Keyword search for a brand, model or product name. Several words are joined
with spaces. If the site finds nothing, bigbang tries fallback queries and
lists them in "hints". For questions about specifications use "facets" and
"browse" instead.`,
		Example: `  bigbang search iphone 17
  bigbang search "rtx 5070" --limit 50 --format text`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.Query = joinArgs(args)
			return serviceCall(cmd, opts, func(ctx context.Context, s *service.Service) (model.ResultPage, error) {
				return s.Search(ctx, in)
			}, writeResultPageText)
		},
	}
	cmd.Flags().IntVar(&in.Page, "page", 0, "page number, from 1 (a page has 25 items)")
	cmd.Flags().IntVar(&in.Limit, "limit", 0, "number of items, default 25, maximum 100")
	return cmd
}

func newCategoriesCommand(opts *GlobalOptions) *cobra.Command {
	var in service.CategoriesInput
	cmd := &cobra.Command{
		Use:   "categories",
		Short: "Show the category tree",
		Long:  "Show the category tree from the cache. Groups hold child categories; only child categories can be browsed.",
		Example: `  bigbang categories --find monitor
  bigbang categories --flat`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serviceCall(cmd, opts, func(ctx context.Context, s *service.Service) (service.CategoriesResult, error) {
				return s.Categories(ctx, in)
			}, writeCategoriesText)
		},
	}
	cmd.Flags().StringVar(&in.Find, "find", "", "fuzzy match on name and slug, ignores diacritics")
	cmd.Flags().BoolVar(&in.Flat, "flat", false, "flat list without the group tree")
	return cmd
}

func newFacetsCommand(opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "facets <category>",
		Short: "Show the filters of a category",
		Long:  "Show filter groups, their options and the price range of one category. Use the labels with \"browse --filter\".",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return serviceCall(cmd, opts, func(ctx context.Context, s *service.Service) (model.CategoryFacets, error) {
				return s.Facets(ctx, service.FacetsInput{Category: args[0]})
			}, writeFacetsText)
		},
	}
}

func newBrowseCommand(opts *GlobalOptions) *cobra.Command {
	var in service.BrowseInput
	cmd := &cobra.Command{
		Use:   "browse <category>",
		Short: "List products of a category with filters and sort",
		Long: `List the products of one category. The category is a slug, a bigbang.rs URL or
a name. Filters use the labels from "facets" as Group=Option. Same group means
OR, different groups mean AND. Prices are whole dinars (RSD).`,
		Example: `  bigbang browse laptopovi --filter "Proizvođač=ASUS" --sort price-asc
  bigbang browse monitori --min-price 20000 --max-price 40000 --format text`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.Category = args[0]
			return serviceCall(cmd, opts, func(ctx context.Context, s *service.Service) (model.ResultPage, error) {
				return s.Browse(ctx, in)
			}, writeResultPageText)
		},
	}
	f := cmd.Flags()
	f.StringArrayVar(&in.Filters, "filter", nil, `filter "Group=Option" (repeatable)`)
	f.IntVar(&in.MinPrice, "min-price", 0, "lowest price in RSD")
	f.IntVar(&in.MaxPrice, "max-price", 0, "highest price in RSD")
	f.StringVar(&in.Sort, "sort", "", "price-asc, price-desc, new, name or default")
	f.IntVar(&in.Page, "page", 0, "page number, from 1 (a page has 25 items)")
	f.IntVar(&in.Limit, "limit", 0, "number of items, default 25, maximum 100")
	return cmd
}

func newProductCommand(opts *GlobalOptions) *cobra.Command {
	var in service.ProductInput
	cmd := &cobra.Command{
		Use:   "product <sku|url>",
		Short: "Show details and specifications of one product",
		Long:  "Show the product page data. The price comes from one extra SKU search; --no-price skips it.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in.Ref = args[0]
			return serviceCall(cmd, opts, func(ctx context.Context, s *service.Service) (service.ProductResult, error) {
				return s.Product(ctx, in)
			}, writeProductText)
		},
	}
	cmd.Flags().BoolVar(&in.NoPrice, "no-price", false, "skip the extra price request")
	return cmd
}

func newCompareCommand(opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "compare <sku|url> <sku|url>...",
		Short: "Compare 2 to 6 products side by side",
		Long:  "Fetch the products and align the specifications by key. Rows that differ have differs=true (marked * in text format).",
		Args:  cobra.ArbitraryArgs, // the service checks the count and returns invalid_input
		RunE: func(cmd *cobra.Command, args []string) error {
			return serviceCall(cmd, opts, func(ctx context.Context, s *service.Service) (service.CompareResult, error) {
				return s.Compare(ctx, service.CompareInput{Refs: args})
			}, writeCompareText)
		},
	}
}

func newCacheCommand(opts *GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cache",
		Short: "Manage the category cache",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "refresh",
			Short: "Fetch the category tree again",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				b, err := opts.newBackend()
				if err != nil {
					return err
				}
				tree, err := b.cat.Refresh(cmd.Context())
				if err != nil {
					return service.ToError(err)
				}
				return writeCacheResult(cmd, opts, map[string]any{
					"refreshed":  true,
					"categories": len(tree),
					"path":       b.cat.Path(),
				}, fmt.Sprintf("refreshed %d top level entries in %s", len(tree), b.cat.Path()))
			},
		},
		&cobra.Command{
			Use:   "clear",
			Short: "Delete all cached data",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				b, err := opts.newBackend()
				if err != nil {
					return err
				}
				if err := b.cat.Clear(); err != nil {
					return service.ToError(err)
				}
				return writeCacheResult(cmd, opts, map[string]any{
					"cleared": true,
					"path":    b.cat.Path(),
				}, "cleared "+b.cat.Path())
			},
		},
		&cobra.Command{
			Use:   "path",
			Short: "Print the cache directory",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				b, err := opts.newBackend()
				if err != nil {
					return err
				}
				// Plain text in both formats: scripts use the path directly.
				_, err = fmt.Fprintln(cmd.OutOrStdout(), b.cat.Path())
				return err
			},
		},
	)
	return cmd
}

func writeCacheResult(cmd *cobra.Command, opts *GlobalOptions, v map[string]any, text string) error {
	if opts.Format == FormatText {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), text)
		return err
	}
	return writeJSON(cmd.OutOrStdout(), v)
}

func newMCPCommand(opts *GlobalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Start the MCP server on stdio",
		Long:  "Start a Model Context Protocol server on stdin and stdout. Logs go to stderr only.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, err := opts.NewService()
			if err != nil {
				return err
			}
			return mcpserver.Run(cmd.Context(), svc, mcpserver.Options{})
		},
	}
}
