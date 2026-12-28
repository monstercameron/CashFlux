// SPDX-License-Identifier: MIT

package pages

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook { return nil }

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{kernel.KeepOnUndo("pages.names", []string{kernel.CustomPages.Table()}, twoPages)}
}

// RuleName says that two pages, whose names it has, would have the same name or address.
const RuleName = "pages.rule.name"

var twoPages = kernel.Twins(kernel.CustomPages, func(a, b domain.CustomPage) bool {
	return sameName(a, b) || a.Slug != "" && a.Slug == b.Slug
}, func(a, b domain.CustomPage) kernel.Problem {
	return kernel.Problem{Field: "name", Code: RuleName, Args: []any{a.Name, b.Name}}
})

func sameName(a, b domain.CustomPage) bool {
	name := strings.TrimSpace(a.Name)
	return name != "" && strings.EqualFold(name, strings.TrimSpace(b.Name))
}
