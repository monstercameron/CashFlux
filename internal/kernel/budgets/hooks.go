// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook { return nil }

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{kernel.KeepOnUndo("budgets.twins", []string{kernel.Budgets.Table()}, scopes, formulaNames)}
}

// What would be wrong with two budgets after an Undo, each with the names of both.
const (
	RuleDuplicate   = "budgets.rule.duplicate"
	RuleFormulaName = "budgets.rule.formulaName"
)

// scopes finds two budgets that count the same spending.
var scopes = kernel.Twins(kernel.Budgets, func(a, b domain.Budget) bool {
	return a.CategoryID != "" && budgeting.SameScope(a, b)
}, func(a, b domain.Budget) kernel.Problem {
	return kernel.Problem{Field: "categories", Code: RuleDuplicate, Args: []any{a.Name, b.Name}}
})

// formulaNames finds two budgets that formulas cannot tell apart.
var formulaNames = kernel.Twins(kernel.Budgets, sameFormulaName, func(a, b domain.Budget) kernel.Problem {
	return kernel.Problem{Field: "formulaName", Code: RuleFormulaName, Args: []any{a.Name, b.Name}}
})

func sameFormulaName(a, b domain.Budget) bool {
	name := engineenv.BudgetVarSlug(cmp.Or(a.VarName, a.Name))
	return name != "" && name == engineenv.BudgetVarSlug(cmp.Or(b.VarName, b.Name))
}
