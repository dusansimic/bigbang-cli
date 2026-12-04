// Package catalog holds the category tree and the facets of each category. It
// caches both on disk, with a time to live.
package catalog

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/site"
	"github.com/dusansimic/bigbang-cli/internal/textnorm"
)

// DefaultTTL is the life time of cached category data.
const DefaultTTL = 24 * time.Hour

const (
	treeFile  = "categories.json"
	facetsDir = "facets"

	maxCandidates  = 8
	maxSuggestions = 5
	// A fuzzy match wins alone when it is at least this good and this much
	// better than the next one.
	minUniqueScore = 0.7
	uniqueMargin   = 0.1
	siteURL        = "https://www.bigbang.rs"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

// Site is the part of site.Site that the catalog uses.
type Site interface {
	Home(ctx context.Context) (site.HomeResult, error)
	CategoryPage(ctx context.Context, slug string) (site.CategoryResult, error)
}

// Options configure a Catalog.
type Options struct {
	// Dir is the cache directory. Empty: os.UserCacheDir()/bigbang.
	Dir string
	// NoCache bypasses disk reads and writes.
	NoCache bool
	// TTL is the life time of cached data. Zero = DefaultTTL.
	TTL time.Duration
	// BaseURL is the site origin. URLs on its host are accepted by Resolve,
	// as are URLs on bigbang.rs.
	BaseURL string
	// Now returns the current time. Tests replace it.
	Now func() time.Time
}

// Catalog gives access to the category tree and the facets.
type Catalog struct {
	site    Site
	dir     string
	noCache bool
	ttl     time.Duration
	now     func() time.Time
	hosts   []string

	mu   sync.Mutex
	tree *treeCache // memory copy for this process
}

type treeCache struct {
	FetchedAt  time.Time        `json:"fetched_at"`
	Categories []model.Category `json:"categories"`
}

// New builds a Catalog over a site.
func New(s Site, opts Options) (*Catalog, error) {
	dir := opts.Dir
	if dir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("catalog: find cache dir: %w", err)
		}
		dir = filepath.Join(base, "bigbang")
	}
	c := &Catalog{
		site:    s,
		dir:     dir,
		noCache: opts.NoCache,
		ttl:     opts.TTL,
		now:     opts.Now,
		hosts:   []string{"bigbang.rs", "www.bigbang.rs"},
	}
	if c.ttl <= 0 {
		c.ttl = DefaultTTL
	}
	if c.now == nil {
		c.now = time.Now
	}
	if opts.BaseURL != "" {
		if u, err := url.Parse(opts.BaseURL); err == nil && u.Hostname() != "" {
			c.hosts = append(c.hosts, strings.ToLower(u.Host), strings.ToLower(u.Hostname()))
		}
	}
	return c, nil
}

// Path returns the cache directory.
func (c *Catalog) Path() string { return c.dir }

func (c *Catalog) fresh(t time.Time) bool {
	age := c.now().Sub(t)
	return age >= 0 && age < c.ttl
}

func (c *Catalog) treePath() string { return filepath.Join(c.dir, treeFile) }

func (c *Catalog) facetsPath(slug string) string {
	return filepath.Join(c.dir, facetsDir, slug+".json")
}

// Categories returns the category tree: groups with their children.
func (c *Catalog) Categories(ctx context.Context) ([]model.Category, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t, ok := c.loadTree(); ok {
		return t.Categories, nil
	}
	return c.fetchTree(ctx)
}

// Refresh fetches the tree again and replaces the cache.
func (c *Catalog) Refresh(ctx context.Context) ([]model.Category, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fetchTree(ctx)
}

func (c *Catalog) loadTree() (*treeCache, bool) {
	if c.tree != nil && c.fresh(c.tree.FetchedAt) {
		return c.tree, true
	}
	if c.noCache {
		return nil, false
	}
	var t treeCache
	if readJSON(c.treePath(), &t) && len(t.Categories) > 0 && c.fresh(t.FetchedAt) {
		c.tree = &t
		return c.tree, true
	}
	return nil, false
}

func (c *Catalog) fetchTree(ctx context.Context) ([]model.Category, error) {
	home, err := c.site.Home(ctx)
	if err != nil {
		return nil, err
	}
	t := &treeCache{FetchedAt: c.now().UTC(), Categories: home.Categories}
	c.tree = t
	if !c.noCache {
		if err := writeJSON(c.treePath(), t); err != nil {
			return nil, err
		}
	}
	return t.Categories, nil
}

// Facets returns the filters of one category. It fetches the category page on
// first use and caches the result. A group page returns *GroupError.
func (c *Catalog) Facets(ctx context.Context, slug string) (model.CategoryFacets, error) {
	slug = strings.ToLower(strings.Trim(strings.TrimSpace(slug), "/"))
	if !slugPattern.MatchString(slug) {
		return model.CategoryFacets{}, fmt.Errorf("%w: bad slug %q", ErrInvalidArg, slug)
	}
	if !c.noCache {
		var f model.CategoryFacets
		if readJSON(c.facetsPath(slug), &f) && f.Category.ID > 0 && c.fresh(f.FetchedAt) {
			return f, nil
		}
	}
	res, err := c.site.CategoryPage(ctx, slug)
	if err != nil {
		return model.CategoryFacets{}, err
	}
	cat := model.Category{Slug: slug, Name: res.Info.Name, URL: siteURL + "/" + slug, ID: res.Info.CID}
	if res.Info.IsGroup() {
		return model.CategoryFacets{}, c.groupError(ctx, cat, res.Info.Children)
	}
	f := model.CategoryFacets{
		Category:  cat,
		PriceMin:  res.Info.PriceMin,
		PriceMax:  res.Info.PriceMax,
		Facets:    res.Info.Facets,
		FetchedAt: c.now().UTC(),
	}
	if f.Facets == nil {
		f.Facets = []model.Facet{}
	}
	if !c.noCache {
		if err := writeJSON(c.facetsPath(slug), f); err != nil {
			return model.CategoryFacets{}, err
		}
	}
	return f, nil
}

// groupError prefers the children of the menu tree: the group page itself
// lists only the links outside of the mega menu.
func (c *Catalog) groupError(ctx context.Context, group model.Category, pageChildren []model.Category) error {
	children := pageChildren
	if tree, err := c.Categories(ctx); err == nil {
		for _, g := range tree {
			if g.Slug == group.Slug && len(g.Children) > 0 {
				children = g.Children
				if group.Name == "" {
					group.Name = g.Name
				}
				break
			}
		}
	} else if ctx.Err() != nil {
		return ctx.Err()
	}
	return &GroupError{Group: group, Children: children}
}

// Invalidate removes the cached facets of one category.
func (c *Catalog) Invalidate(slug string) error {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if !slugPattern.MatchString(slug) {
		return fmt.Errorf("%w: bad slug %q", ErrInvalidArg, slug)
	}
	return removeFile(c.facetsPath(slug))
}

// Clear removes all cached data.
func (c *Catalog) Clear() error {
	c.mu.Lock()
	c.tree = nil
	c.mu.Unlock()
	if err := removeFile(c.treePath()); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(c.dir, facetsDir)); err != nil {
		return fmt.Errorf("catalog: remove facets cache: %w", err)
	}
	return nil
}

// Flatten returns all categories of a tree without duplicates (a category can
// be in several groups; the first one wins, a group wins over a leaf). Groups
// keep their Children.
func Flatten(tree []model.Category) []model.Category {
	var out []model.Category
	index := map[string]int{}
	add := func(cat model.Category) {
		if i, ok := index[cat.Slug]; ok {
			if len(out[i].Children) == 0 && len(cat.Children) > 0 {
				out[i] = cat
			}
			return
		}
		index[cat.Slug] = len(out)
		out = append(out, cat)
	}
	for _, g := range tree {
		add(g)
	}
	for _, g := range tree {
		for _, ch := range g.Children {
			add(ch)
		}
	}
	return out
}

// Resolve finds a category by slug, URL or name. The order is exact slug,
// exact name (ignoring case and diacritics), then fuzzy match.
func (c *Catalog) Resolve(ctx context.Context, arg string) (model.Category, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return model.Category{}, fmt.Errorf("%w: empty", ErrInvalidArg)
	}
	if strings.Contains(arg, "://") {
		slug, err := c.slugFromURL(arg)
		if err != nil {
			return model.Category{}, err
		}
		arg = slug
	}
	tree, err := c.Categories(ctx)
	if err != nil {
		return model.Category{}, err
	}
	return resolveIn(Flatten(tree), arg)
}

func (c *Catalog) slugFromURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%w: bad URL %q", ErrInvalidArg, raw)
	}
	if !slices.Contains(c.hosts, strings.ToLower(u.Host)) && !slices.Contains(c.hosts, strings.ToLower(u.Hostname())) {
		return "", fmt.Errorf("%w: URL %q is not on bigbang.rs", ErrInvalidArg, raw)
	}
	seg, _, _ := strings.Cut(strings.Trim(u.Path, "/"), "/")
	if seg == "" {
		return "", fmt.Errorf("%w: URL %q has no category path", ErrInvalidArg, raw)
	}
	return seg, nil
}

type scored struct {
	cat   model.Category
	score float64
}

func resolveIn(all []model.Category, arg string) (model.Category, error) {
	lower := strings.ToLower(arg)
	for _, cat := range all {
		if strings.ToLower(cat.Slug) == lower {
			return cat, nil
		}
	}
	folded := textnorm.Fold(textnorm.Transliterate(arg))
	var exact []model.Category
	for _, cat := range all {
		if textnorm.Fold(cat.Name) == folded {
			exact = append(exact, cat)
		}
	}
	switch len(exact) {
	case 1:
		return exact[0], nil
	case 0:
	default:
		return model.Category{}, &AmbiguousError{Arg: arg, Candidates: top(exact, maxCandidates)}
	}

	var hits []scored
	for _, cat := range all {
		if s := Score(arg, cat); s > 0 {
			hits = append(hits, scored{cat, s})
		}
	}
	sortScored(hits)
	switch {
	case len(hits) == 0:
		return model.Category{}, &NotFoundError{Arg: arg, Suggestions: suggest(all, arg)}
	case hits[0].score >= minUniqueScore && (len(hits) == 1 || hits[0].score-hits[1].score >= uniqueMargin):
		return hits[0].cat, nil
	}
	cands := make([]model.Category, 0, maxCandidates)
	for _, h := range hits[:min(len(hits), maxCandidates)] {
		cands = append(cands, h.cat)
	}
	return model.Category{}, &AmbiguousError{Arg: arg, Candidates: cands}
}

// Score is the fuzzy score of a query against the name and the slug of a
// category, from 0 (no match) to 1.
func Score(query string, cat model.Category) float64 {
	return max(textnorm.MatchScore(query, cat.Name), textnorm.MatchScore(query, cat.Slug))
}

func sortScored(s []scored) {
	slices.SortStableFunc(s, func(a, b scored) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		if d := len(a.cat.Name) - len(b.cat.Name); d != 0 {
			return d
		}
		return strings.Compare(a.cat.Slug, b.cat.Slug)
	})
}

func top(cats []model.Category, n int) []model.Category {
	return slices.Clone(cats[:min(len(cats), n)])
}

// suggest returns loose matches: categories that match any single token.
func suggest(all []model.Category, arg string) []model.Category {
	var hits []scored
	for _, cat := range all {
		best := 0.0
		for _, tok := range textnorm.Tokens(arg) {
			best = max(best, Score(tok, cat))
		}
		if best > 0 {
			hits = append(hits, scored{cat, best})
		}
	}
	sortScored(hits)
	out := make([]model.Category, 0, maxSuggestions)
	for _, h := range hits[:min(len(hits), maxSuggestions)] {
		out = append(out, h.cat)
	}
	return out
}

// Find returns the categories that match text, best first. It scores name and
// slug. The result has no duplicates.
func Find(tree []model.Category, text string) []model.Category {
	var hits []scored
	for _, cat := range Flatten(tree) {
		if s := Score(text, cat); s > 0 {
			hits = append(hits, scored{cat, s})
		}
	}
	sortScored(hits)
	out := make([]model.Category, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.cat)
	}
	return out
}

// IsGroup reports whether a tree entry is a group (it has children).
func IsGroup(cat model.Category) bool { return len(cat.Children) > 0 }
