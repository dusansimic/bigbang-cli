package catalog

import (
	"errors"
	"fmt"
	"strings"

	"github.com/dusansimic/bigbang-cli/internal/model"
)

// ErrInvalidArg means the category argument is not usable (empty, bad slug,
// foreign host).
var ErrInvalidArg = errors.New("catalog: invalid category argument")

// AmbiguousError means more than one category matches the argument.
type AmbiguousError struct {
	Arg        string
	Candidates []model.Category // best first, at most 8
}

func (e *AmbiguousError) Error() string {
	names := make([]string, 0, len(e.Candidates))
	for _, c := range e.Candidates {
		names = append(names, fmt.Sprintf("%s (%s)", c.Slug, c.Name))
	}
	return fmt.Sprintf("category %q is ambiguous; candidates: %s", e.Arg, strings.Join(names, ", "))
}

// NotFoundError means no category matches the argument.
type NotFoundError struct {
	Arg         string
	Suggestions []model.Category // loose matches, can be empty
}

func (e *NotFoundError) Error() string {
	if len(e.Suggestions) == 0 {
		return fmt.Sprintf("category %q not found", e.Arg)
	}
	names := make([]string, 0, len(e.Suggestions))
	for _, c := range e.Suggestions {
		names = append(names, fmt.Sprintf("%s (%s)", c.Slug, c.Name))
	}
	return fmt.Sprintf("category %q not found; did you mean: %s", e.Arg, strings.Join(names, ", "))
}

// GroupError means the category is a group page: it has no filters and no
// products, only child categories.
type GroupError struct {
	Group    model.Category
	Children []model.Category
}

func (e *GroupError) Error() string {
	names := make([]string, 0, len(e.Children))
	for _, c := range e.Children {
		names = append(names, c.Slug)
	}
	return fmt.Sprintf("category %q is a group, not a category; use one of its children: %s",
		e.Group.Slug, strings.Join(names, ", "))
}
