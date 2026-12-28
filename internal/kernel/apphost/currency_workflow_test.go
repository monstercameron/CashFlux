// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A workflow moves $50.00 a week out of an account in which nothing is recorded yet. The currency of the account is
// corrected to yen. The form allows that, and the workflow then moves 5,000 yen, where a rule for spare money or a
// waiting transfer would have kept the form from changing the currency.
func TestTheCurrencyStaysWhileAWorkflowMovesMoneyInIt(t *testing.T) {
	e := newBooks(t)
	e.rate("JPY", "0.0067")
	e.account("new", "New", domain.TypeChecking, "USD", 0)
	e.account("sav", "Savings", domain.TypeSavings, "USD", 0)
	fifty := dollars(50_00)
	_, err := e.h.Workflows.Add(e.ctx, workflows.Draft{ID: "w", Name: "Weekly", On: true,
		Start:   workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Weekly, FirstDay: e.day(20)},
		Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "new", ToAccountID: "sav", Amount: &fifty}}})
	e.ok(err)
	form, err := e.h.Accounts.Form(e.ctx, "new")
	e.ok(err)
	edit := form.Edit
	edit.Details.Currency, edit.Details.Opening = "JPY", money.New(0, "JPY")
	if _, err = e.h.Accounts.Edit(e.ctx, edit); err == nil || !form.CurrencyFixed {
		t.Errorf("the currency can change while a workflow moves $50.00: %v", err)
	}
	e.now = e.now.AddDate(0, 0, 6)
	_, err = e.h.Workflows.RunDue(e.ctx)
	e.ok(err)
	for _, moved := range e.app.Transactions() {
		if moved.AccountID == "new" && moved.Amount != dollars(-50_00) {
			t.Errorf("a workflow that was to move $50.00 moved %v", moved.Amount)
		}
	}
}
