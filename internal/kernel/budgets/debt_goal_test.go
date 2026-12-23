// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What is left over is set aside in an account. A goal that pays off a debt has nothing set aside, so the
// money would be nowhere to see (#734).
func TestLeftoverDoesNotGoToAGoalForADebt(t *testing.T) {
	f, api := withLeftover(t, 0)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: usd(-90000)})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "payoff", Name: "Pay off the loan", AccountID: "loan", TargetAmount: usd(90000), CurrentAmount: money.Zero("USD")})
	now := leftover(t, api, "")
	if len(now.Goals) == 0 {
		t.Fatal("no goal is offered")
	}
	for _, goal := range now.Goals {
		if goal.ID == "payoff" {
			t.Error("the goal for the debt is offered")
		}
	}
	if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "payoff"}); err == nil {
		t.Error("the goal for the debt was taken")
	}
	// A rule that named it before it paid off the debt moves nothing.
	raw := `{"enabled":true,"budgetIds":["groceries-budget"],"targetGoalId":"payoff"}`
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rule", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, "cashflux:budgets:sweepconfig", raw)
	}}); err != nil {
		t.Fatal(err)
	}
	if now := leftover(t, api, ""); !now.Amount.IsZero() {
		t.Errorf("%v can be moved to it", now.Amount)
	}
}
