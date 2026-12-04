//go:build integration

package catalog_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/dusansimic/bigbang-cli/internal/catalog"
	"github.com/dusansimic/bigbang-cli/internal/client"
	"github.com/dusansimic/bigbang-cli/internal/site"
	"github.com/dusansimic/bigbang-cli/internal/tools/fakesite"
)

func TestCatalogAgainstFakesite(t *testing.T) {
	fake := fakesite.NewT(t, fakesite.Options{})
	c, err := client.New(client.Options{BaseURL: fake.URL(), RPS: -1})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cat, err := catalog.New(site.New(c), catalog.Options{
		Dir: filepath.Join(t.TempDir(), "cache"), BaseURL: fake.URL(), Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tree, err := cat.Categories(ctx)
	if err != nil || len(tree) != 20 {
		t.Fatalf("groups = %d err=%v", len(tree), err)
	}
	if n := len(catalog.Flatten(tree)); n < 300 {
		t.Fatalf("categories = %d", n)
	}
	for _, arg := range []string{"laptopovi", fake.URL() + "/laptopovi/", "Laptopovi"} {
		got, err := cat.Resolve(ctx, arg)
		if err != nil || got.Slug != "laptopovi" {
			t.Fatalf("Resolve(%q) = %+v, %v", arg, got, err)
		}
	}
	g, err := cat.Resolve(ctx, "laptopovi-i-tableti")
	if err != nil || len(g.Children) == 0 {
		t.Fatalf("group = %+v, %v", g, err)
	}
	if _, err := cat.Facets(ctx, "laptopovi-i-tableti"); err == nil {
		t.Fatal("want group error")
	} else {
		var ge *catalog.GroupError
		if !errors.As(err, &ge) || len(ge.Children) == 0 {
			t.Fatalf("err = %v", err)
		}
	}
	f, err := cat.Facets(ctx, "laptopovi")
	if err != nil || f.Category.ID != 2 {
		t.Fatalf("facets = %+v, %v", f.Category, err)
	}
	if _, err := cat.Facets(ctx, "laptopovi"); err != nil || fake.Stats().Paths["/laptopovi"] != 1 {
		t.Fatalf("cache: %v %+v", err, fake.Stats())
	}
	now = now.Add(25 * time.Hour)
	if _, err := cat.Facets(ctx, "laptopovi"); err != nil || fake.Stats().Paths["/laptopovi"] != 2 {
		t.Fatalf("expired: %v %+v", err, fake.Stats())
	}
	if _, err := cat.Facets(ctx, "nema-takve"); err == nil {
		t.Fatal("want 404 error")
	}
}
