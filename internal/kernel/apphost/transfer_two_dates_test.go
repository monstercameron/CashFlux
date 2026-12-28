// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// Two regular items, one that puts money aside and one that brings it in, were joined to the one transfer that they
// are. The books then warned that it pays two due dates, although each side pays the one of its own item.
func TestATransferWhoseSidesPayTheirOwnDueDates(t *testing.T) {
	u := newUndoing(t)
	u.account("b", "Savings", domain.TypeSavings, 0)
	u.category("c-in", "Arriving", categories.Income)
	u.done(u.h.Recurring.Add(u.ctx, recurring.Draft{ID: "put", Name: "Put aside", Amount: dollars(-40_00), AccountID: "a", CategoryID: "c-food", Cadence: domain.CadenceMonthly, NextDue: aprilDay(10), PostsItself: true}))
	u.done(u.h.Recurring.Add(u.ctx, recurring.Draft{ID: "get", Name: "Arrives", Amount: dollars(40_00), AccountID: "b", CategoryID: "c-in", Cadence: domain.CadenceMonthly, NextDue: aprilDay(10), PostsItself: true}))
	_, err := u.h.Recurring.PostDue(u.ctx)
	u.ok(err)
	var refs []transactions.Ref
	for _, id := range []string{"put", "get"} {
		got, err := u.h.Transactions.Refs(u.ctx, []string{transfer.RowID(bills.BookingID(id, aprilDay(10)), "transaction")})
		u.ok(err)
		refs = append(refs, got...)
	}
	paired := u.done(u.h.Transactions.MakeTransfer(u.ctx, transactions.Pairing{Transaction: refs[0], Other: &refs[1]}))
	settings := u.app.Settings()
	marked, _ := u.app.GetKV(bills.PaidKey)
	paid, err := bills.Paid(marked)
	u.ok(err)
	for _, found := range integrity.Run(integrity.Input{Accounts: u.app.Accounts(), Transactions: u.app.Transactions(), Recurring: u.app.Recurring(),
		Links: u.app.TxnLinks(), Paid: paid, Rates: settings.RatesIn(settings.BaseCurrency), Today: u.h.Kernel.Today()}) {
		t.Errorf("the books: %+v", found)
	}
	for _, step := range []string{"undone", "put back"} {
		if got := u.undo(paired.EntryID); got != "" {
			t.Errorf("the transfer cannot be %s: %q", step, got)
		}
	}
}
