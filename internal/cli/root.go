// Package cli holds the cobra commands of bigbang.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/dusansimic/bigbang-cli/internal/buildinfo"
)

// Default values of the global flags.
const (
	DefaultBaseURL = "https://www.bigbang.rs"
	DefaultRPS     = 1.0
	FormatJSON     = "json"
	FormatText     = "text"
)

// GlobalOptions holds the values of the persistent flags.
type GlobalOptions struct {
	Format    string
	RPS       float64
	CacheDir  string
	NoCache   bool
	UserAgent string
	BaseURL   string
}

// NewRootCommand builds the root command with its subcommands.
func NewRootCommand() *cobra.Command {
	return newRootCommand(&GlobalOptions{})
}

// newRootCommand builds the root command that fills opts from its flags.
func newRootCommand(opts *GlobalOptions) *cobra.Command {
	root := &cobra.Command{
		Use:           "bigbang",
		Short:         "Search the bigbang.rs shop for AI agents",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(_ *cobra.Command, _ []string) error {
			if opts.Format != FormatJSON && opts.Format != FormatText {
				return fmt.Errorf("invalid --format %q: use %q or %q", opts.Format, FormatJSON, FormatText)
			}
			return nil
		},
	}

	flags := root.PersistentFlags()
	flags.StringVar(&opts.Format, "format", FormatJSON, "output format: json or text")
	flags.Float64Var(&opts.RPS, "rps", envFloat("BIGBANG_RPS", DefaultRPS), "maximum requests per second (env BIGBANG_RPS)")
	flags.StringVar(&opts.CacheDir, "cache-dir", os.Getenv("BIGBANG_CACHE_DIR"), "cache directory (env BIGBANG_CACHE_DIR)")
	flags.BoolVar(&opts.NoCache, "no-cache", false, "do not read or write the disk cache")
	flags.StringVar(&opts.UserAgent, "user-agent", "", "User-Agent header sent to the site")
	flags.StringVar(&opts.BaseURL, "base-url", envString("BIGBANG_BASE_URL", DefaultBaseURL), "site origin (env BIGBANG_BASE_URL)")

	root.AddCommand(
		newVersionCommand(),
		newSearchCommand(opts),
		newCategoriesCommand(opts),
		newFacetsCommand(opts),
		newBrowseCommand(opts),
		newProductCommand(opts),
		newCompareCommand(opts),
		newCacheCommand(opts),
		newMCPCommand(opts),
		newSkillCommand(opts),
	)

	return root
}

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version information as JSON",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return writeJSON(cmd.OutOrStdout(), buildinfo.Get())
		},
	}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	return nil
}

// Execute runs the root command and exits with a non-zero code on error.
// SIGINT and SIGTERM cancel the context of the running command.
func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := Run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// Run executes bigbang with args and returns the exit code. Errors are written
// to stderr as JSON: {"error": {"code", "message", "candidates"}}.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cmd := NewRootCommand()
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	if err := cmd.ExecuteContext(ctx); err != nil {
		return writeError(stderr, err)
	}
	return 0
}

func envString(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envFloat(key string, fallback float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f <= 0 {
		return fallback
	}
	return f
}
