// SPDX-License-Identifier: MIT

package engineenv

import (
	"strconv"
	"strings"
)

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
