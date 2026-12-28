// SPDX-License-Identifier: MIT

package engineenv

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Slug is what a name is in a formula: small letters, digits and single underscores. It is empty for a name without
// letters and digits.
func Slug(name string) string { return budgetVarSlug(name) }

// byAge returns records with the oldest first, and those of one age by id, so that of two with one name the older one has it
// in formulas and the newer one a number behind it. The oldest are those that do not say when they were made.
func byAge[T any](records []T, made func(T) (at time.Time, id string)) []T {
	return slices.SortedStableFunc(slices.Values(records), func(a, b T) int {
		at, one := made(a)
		bt, other := made(b)
		return cmp.Or(at.Compare(bt), cmp.Compare(one, other))
	})
}

// budgetVarSlug turns a budget name into a formula-safe variable segment: lowercase,
// with every run of non-alphanumeric characters collapsed to a single underscore and
// edges trimmed. "Baby & Childcare" → "baby_childcare".
func budgetVarSlug(name string) string {
	var sb strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			sb.WriteRune(r)
			prevUnderscore = false
		default:
			if !prevUnderscore && sb.Len() > 0 {
				sb.WriteByte('_')
				prevUnderscore = true
			}
		}
	}
	return strings.TrimRight(sb.String(), "_")
}

// names are the variable names that are taken.
type names map[string]bool

// next returns the slug of a name, with a number behind it (_2, _3) when it is taken. It is empty for a name
// without letters and digits, which gets no variables.
func (n names) next(name string) string {
	slug := budgetVarSlug(name)
	if slug == "" {
		return ""
	}
	free := slug
	for i := 2; n[free]; i++ {
		free = slug + "_" + strconv.Itoa(i)
	}
	n[free] = true
	return free
}
