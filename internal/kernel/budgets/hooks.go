// SPDX-License-Identifier: MIT

package budgets

import (
	"cmp"
	"errors"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{{Name: "budgets.weeks", Tables: []string{kernel.Budgets.Table(), kernel.SettingValues.Table()}, Run: kernelread.SettleBudgets, Mends: true}}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{{Name: "budgets.twins", Tables: []string{kernel.Budgets.Table()}, Run: keepApart}}
}

// What would be wrong with two budgets after an Undo, each with the names of both.
const (
	RuleDuplicate   = "budgets.rule.duplicate"
	RuleFormulaName = "budgets.rule.formulaName"
)

// keepApart refuses an Undo that makes two budgets the same where the forms would have refused it, and no other one.
// Only the form for a new budget refuses a second one for the same spending: another rhythm, owner or category may make
// two of a kind. So a budget that comes back is refused only beside one that was added since it went. Two that formulas
// cannot tell apart are refused unless they were so before. A removed budget that past months still count is gone here.
func keepApart(tx *kernel.Tx) error {
	if !tx.Undoing() {
		return nil
	}
	all, err := kernelread.LiveBudgets(tx)
	if err != nil {
		return err
	}
	for i, a := range all {
		for _, b := range all[i+1:] {
			if !tx.Writes(kernel.RefOf(kernel.Budgets, a.ID)) && !tx.Writes(kernel.RefOf(kernel.Budgets, b.ID)) {
				continue
			}
			sameSpending, sameName := a.CategoryID != "" && budgeting.SameScope(a, b), sameFormulaName(a, b)
			if !sameSpending && !sameName {
				continue
			}
			stood, err := standingThen(tx, a, b)
			if err != nil {
				return err
			}
			if sameSpending && stood.addedBeside {
				return kernel.Breaks(kernel.Problem{Field: "categories", Code: RuleDuplicate, Args: []any{a.Name, b.Name}})
			}
			if sameName && !stood.sameName {
				return kernel.Breaks(kernel.Problem{Field: "formulaName", Code: RuleFormulaName, Args: []any{a.Name, b.Name}})
			}
		}
	}
	return nil
}

// then is how two budgets stood before the change that an Undo takes back, and before the Undo.
type then struct {
	addedBeside bool // the Undo brings one of them back, and the other was added since
	sameName    bool // formulas could not tell them apart
}

func standingThen(tx *kernel.Tx, a, b domain.Budget) (then, error) {
	wasA, thereA, errA := kernel.Earlier(tx, kernel.Budgets, a.ID)
	wasB, thereB, errB := kernel.Earlier(tx, kernel.Budgets, b.ID)
	nowA, isA, errC := kernel.Get(tx.Before(), kernel.Budgets, a.ID)
	nowB, isB, errD := kernel.Get(tx.Before(), kernel.Budgets, b.ID)
	thereA, thereB = thereA && wasA.EndedOn.IsZero(), thereB && wasB.EndedOn.IsZero()
	isA, isB = isA && nowA.EndedOn.IsZero(), isB && nowB.EndedOn.IsZero()
	return then{
		addedBeside: !isA && !thereB || !isB && !thereA,
		sameName:    thereA && thereB && sameFormulaName(wasA, wasB) || isA && isB && sameFormulaName(nowA, nowB),
	}, errors.Join(errA, errB, errC, errD)
}

// sameFormulaName reports whether formulas cannot tell two budgets apart.
func sameFormulaName(a, b domain.Budget) bool {
	name := engineenv.BudgetVarSlug(cmp.Or(a.VarName, a.Name))
	return name != "" && name == engineenv.BudgetVarSlug(cmp.Or(b.VarName, b.Name))
}
