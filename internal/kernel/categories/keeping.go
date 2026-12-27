// SPDX-License-Identifier: MIT

package categories

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// What would be wrong with the categories after a change, each with the names of what does not go together.
// The form refuses the same with codes of its own, before anybody saves.
const (
	RuleCircle = "categories.rule.circle" // two categories that are part of each other
	RuleKind   = "categories.rule.kind"   // a category and what it is part of
	RuleName   = "categories.rule.name"   // the name that two in one place have
)

// circle returns the categories that are part of each other when one stands below itself, beginning with it.
func circle(id string, partOf func(id string) string) []string {
	path := []string{id}
	for above := partOf(id); above != ""; above = partOf(above) {
		if above == id {
			return path
		}
		if slices.Contains(path, above) {
			return nil // it leads to a circle that it is not part of
		}
		path = append(path, above)
	}
	return nil
}

// sameName reports whether two categories in one place cannot be told apart.
func sameName(a, b domain.Category) bool { return a.ID != b.ID && catname.EqualNames(a.Name, b.Name) }

// tree finds categories that are part of each other and those of another kind than what they are part of.
func tree(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
	all, err := kernel.ByID(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	var out []kernel.Breach
	partOf := func(id string) string { return all[id].ParentID }
	for _, c := range all {
		above, there := all[c.ParentID]
		if !there || !slices.Contains(touched.IDs(kernel.Categories.Table()), c.ID) && !slices.Contains(touched.IDs(kernel.Categories.Table()), above.ID) {
			continue
		}
		if ring := circle(c.ID, partOf); ring != nil {
			breach := kernel.Breach{Problem: kernel.Problem{Field: "partOf", Code: RuleCircle, Args: []any{c.Name, above.Name}}}
			for _, id := range ring {
				breach.Records = append(breach.Records, kernel.RefOf(kernel.Categories, id))
			}
			out = append(out, breach)
		}
		if kindOf(c) != kindOf(above) {
			out = append(out, between(RuleKind, c, above, c.Name, above.Name))
		}
	}
	return inOneOrder(out), nil
}

// names finds two categories in one place that nobody can tell apart.
func names(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
	all, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	var out []kernel.Breach
	for _, c := range all {
		if !slices.Contains(touched.IDs(kernel.Categories.Table()), c.ID) {
			continue
		}
		for _, other := range all {
			if other.ParentID == c.ParentID && sameName(c, other) {
				out = append(out, between(RuleName, c, other, c.Name))
			}
		}
	}
	return inOneOrder(out), nil
}

func between(code string, a, b domain.Category, args ...any) kernel.Breach {
	return kernel.Breach{
		Problem: kernel.Problem{Field: "partOf", Code: code, Args: args},
		Records: []kernel.RecordRef{kernel.RefOf(kernel.Categories, a.ID), kernel.RefOf(kernel.Categories, b.ID)},
	}
}

// inOneOrder makes sure that a preview and the command name the same breach first.
func inOneOrder(found []kernel.Breach) []kernel.Breach {
	slices.SortStableFunc(found, func(a, b kernel.Breach) int {
		return cmp.Or(cmp.Compare(a.Problem.Code, b.Problem.Code), cmp.Compare(a.Records[0].ID, b.Records[0].ID))
	})
	return found
}
