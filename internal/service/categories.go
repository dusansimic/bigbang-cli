package service

import (
	"context"

	"github.com/dusansimic/bigbang-cli/internal/catalog"
	"github.com/dusansimic/bigbang-cli/internal/model"
)

// CategoriesInput is the input of Categories.
type CategoriesInput struct {
	Find string `json:"find,omitempty" jsonschema:"Fuzzy match on category name and slug (ignores diacritics). Returns a flat list, best match first."`
	Flat bool   `json:"flat,omitempty" jsonschema:"Return a flat list of categories without the group tree."`
}

// CategoriesResult is the output of Categories.
type CategoriesResult struct {
	Count      int              `json:"count"`
	Categories []model.Category `json:"categories"`
	Hints      []string         `json:"hints,omitempty"`
}

// Categories returns the category tree, or a flat list with Find or Flat.
// Groups (entries with children) cannot be browsed: use their children.
func (s *Service) Categories(ctx context.Context, in CategoriesInput) (CategoriesResult, error) {
	tree, err := s.cat.Categories(ctx)
	if err != nil {
		return CategoriesResult{}, ToError(err)
	}
	res := CategoriesResult{}
	switch {
	case in.Find != "":
		res.Categories = catalog.Find(tree, in.Find)
		if len(res.Categories) == 0 {
			res.Hints = append(res.Hints, "no category matches "+quote(in.Find)+"; try a shorter or a singular word")
		}
	case in.Flat:
		res.Categories = catalog.Flatten(tree)
	default:
		res.Categories = tree
		res.Count = countUnique(tree)
		return res, nil
	}
	// A flat list shows groups without their children to keep it short.
	flat := make([]model.Category, len(res.Categories))
	for i, c := range res.Categories {
		c.Children = nil
		flat[i] = c
	}
	res.Categories = flat
	res.Count = len(flat)
	return res, nil
}

func countUnique(tree []model.Category) int { return len(catalog.Flatten(tree)) }

// FacetsInput is the input of Facets.
type FacetsInput struct {
	Category string `json:"category" jsonschema:"Category slug (laptopovi), full bigbang.rs URL, or name (Graficke kartice)."`
}

// Facets returns the filter groups, the options and the price range of one
// category.
func (s *Service) Facets(ctx context.Context, in FacetsInput) (model.CategoryFacets, error) {
	cat, err := s.resolveLeaf(ctx, in.Category)
	if err != nil {
		return model.CategoryFacets{}, err
	}
	f, err := s.cat.Facets(ctx, cat.Slug)
	if err != nil {
		return model.CategoryFacets{}, ToError(err)
	}
	return mergeCategory(f, cat), nil
}

// resolveLeaf resolves a category argument and rejects groups.
func (s *Service) resolveLeaf(ctx context.Context, arg string) (model.Category, error) {
	if arg == "" {
		return model.Category{}, invalid("category is required")
	}
	cat, err := s.cat.Resolve(ctx, arg)
	if err != nil {
		return model.Category{}, ToError(err)
	}
	if len(cat.Children) > 0 {
		return model.Category{}, ToError(&catalog.GroupError{Group: cat, Children: cat.Children})
	}
	return cat, nil
}

// mergeCategory keeps the id and URL of the facets and takes the name and the
// parent from the tree.
func mergeCategory(f model.CategoryFacets, tree model.Category) model.CategoryFacets {
	if tree.Name != "" {
		f.Category.Name = tree.Name
	}
	f.Category.Parent = tree.Parent
	return f
}
