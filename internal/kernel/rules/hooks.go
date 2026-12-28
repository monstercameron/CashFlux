// SPDX-License-Identifier: MIT

package rules

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook { return nil }

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{kernel.KeepOnUndo("rules.names", []string{kernel.PayeeAliases.Table()}, twoNames)}
}

// RuleName says that something on statements would have two names, which it has as well.
const RuleName = "rules.rule.name"

var twoNames = kernel.Twins(kernel.PayeeAliases, sameRaw, func(a, b domain.PayeeAlias) kernel.Problem {
	return kernel.Problem{Field: "raw", Code: RuleName, Args: []any{a.RawPayee, a.Display, b.Display}}
})
