// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// oldMatch is one that a released version made. Its id is random, so two devices could each match another payment to
// one due date, or one payment to two.
type oldMatch struct {
	payment, bill string
	due           int // the day in April, or in May from 31 on
}

// matchedBefore is a household with a gym and a pool of $45.00, which are due on the 5th of every month, three
// payments of the gym, and old matches.
func matchedBefore(t *testing.T, days map[string]int, matches ...oldMatch) *undoing {
	t.Helper()
	u := newUndoing(t)
	for _, id := range []string{"gym", "pool"} {
		u.done(u.h.Recurring.Add(u.ctx, recurring.Draft{ID: id, Name: id, Amount: dollars(-45_00), Cadence: domain.CadenceMonthly, NextDue: aprilDay(35), AccountID: "a", CategoryID: "c-food"}))
	}
	for id, day := range days {
		u.ok(u.app.Store().PutTransaction(domain.Transaction{ID: id, AccountID: "a", Date: aprilDay(day), Payee: "gym", Desc: "gym", Amount: dollars(-45_00), CategoryID: "c-food"}))
	}
	for i, m := range matches {
		u.ok(u.app.Store().PutTxnLink(domain.TxnLink{ID: "old-" + string(rune('a'+i)), Kind: domain.TxnLinkBillMatch, TxnIDs: []string{m.payment}, RecurringID: m.bill, OccurrenceDate: aprilDay(m.due), CreatedAt: u.now}))
	}
	u.ok(u.app.AfterReversal())
	return u
}

func (u *undoing) matches() map[string]string {
	out := map[string]string{}
	for _, link := range u.app.TxnLinks() {
		if item, due, ok := link.OccurrenceRef(); ok {
			out[link.ID] = billmatch.Key(item, due) + " " + link.Primary()
		}
	}
	return out
}

// Old matches that break the rule of today stop nothing that has nothing to do with them, and stay as they are.
func TestOldMatchesStopNothingElse(t *testing.T) {
	early := map[string]int{"one": 5, "two": 6, "three": 4}
	for name, matches := range map[string][]oldMatch{
		"two payments for one due date":         {{"one", "gym", 5}, {"two", "gym", 5}},
		"three payments for one due date":       {{"one", "gym", 5}, {"two", "gym", 5}, {"three", "gym", 5}},
		"one payment for two due dates":         {{"one", "gym", 5}, {"one", "gym", -26}},
		"one payment for two bills":             {{"one", "gym", 5}, {"one", "pool", 5}},
		"a payment of a bill that is gone":      {{"one", "lost", 5}, {"two", "lost", 5}},
		"two payments, one of them for two":     {{"one", "gym", 5}, {"two", "gym", 5}, {"two", "pool", 5}},
		"two payments for the next due date":    {{"one", "gym", 35}, {"two", "gym", 35}},
		"the payment of a due date that is not": {{"one", "gym", 9}, {"two", "gym", 9}},
	} {
		t.Run(name, func(t *testing.T) {
			for what, do := range map[string]func(u *undoing) (kernel.Receipt, error){
				"a payment at the bakery": func(u *undoing) (kernel.Receipt, error) {
					amount := dollars(3_20)
					return u.h.Transactions.Add(u.ctx, transactions.Draft{ID: "bakery", AccountID: "a", CategoryID: "c-food", Payee: "Bakery", Amount: &amount, Day: aprilDay(15)})
				},
				"another payment of the gym": func(u *undoing) (kernel.Receipt, error) {
					amount := dollars(45_00)
					return u.h.Transactions.Add(u.ctx, transactions.Draft{ID: "again", AccountID: "a", CategoryID: "c-food", Payee: "gym", Amount: &amount, Day: aprilDay(7)})
				},
				"matching as the app opens": func(u *undoing) (kernel.Receipt, error) { return u.h.Recurring.Match(u.ctx) },
				"pausing the bill":          func(u *undoing) (kernel.Receipt, error) { return u.h.Recurring.Pause(u.ctx, "gym", true) },
				"tracking the same charges": func(u *undoing) (kernel.Receipt, error) {
					return u.h.Recurring.Track(u.ctx, recurring.Charge{ID: "new", Name: "gym", Amount: dollars(-45_00), Cadence: domain.CadenceMonthly, LastSeen: aprilDay(6), AccountID: "a", TransactionIDs: []string{"one", "two", "three"}})
				},
				"a bill made from a payment": func(u *undoing) (kernel.Receipt, error) {
					return u.h.Recurring.Add(u.ctx, recurring.Draft{ID: "new", Name: "gym", Amount: dollars(-45_00), Cadence: domain.CadenceMonthly, NextDue: aprilDay(36), AccountID: "a", CategoryID: "c-food", PaidWith: "two"})
				},
				"removing a payment": func(u *undoing) (kernel.Receipt, error) {
					d, err := u.h.Transactions.Transaction(u.ctx, "three")
					u.ok(err)
					return u.h.Transactions.Remove(u.ctx, []transactions.Ref{{ID: "three", Stamp: d.Stamp}})
				},
			} {
				u := matchedBefore(t, early, matches...)
				before := u.matches()
				receipt, err := do(u)
				if err != nil {
					t.Errorf("%s: %v", what, err)
					continue
				}
				after := u.matches()
				for id, match := range before {
					if after[id] != match && what != "removing a payment" {
						t.Errorf("%s: the match %q has become %q", what, match, after[id])
					}
				}
				if receipt.Changed() {
					u.now = u.now.Add(1)
					back, err := u.h.Kernel.Undo(u.ctx, receipt)
					u.done(back, err)
					u.done(u.h.Kernel.Undo(u.ctx, back))
				}
			}
		})
	}
}

// A payment of $45.00 that is entered for later is still in the account and not free. It is taken off once, however
// many old matches it has, and a due date with two payments counts as one.
func TestOldMatchesCountOnce(t *testing.T) {
	left := func(u *undoing) money.Money {
		home, err := u.h.Dashboard.Page(u.ctx, dashboard.View{})
		u.ok(err)
		return home.Spendable.Left.Amount
	}
	later := map[string]int{"one": 25, "two": 26}
	want := left(matchedBefore(t, later, oldMatch{"one", "gym", 5}))
	if none := left(matchedBefore(t, later)); none.Amount-want.Amount != 45_00 {
		t.Fatalf("%v can be spent without a match, and %v with one", none, want)
	}
	for name, matches := range map[string][]oldMatch{
		"one payment for two due dates": {{"one", "gym", 5}, {"one", "gym", -26}},
		"one payment for two bills":     {{"one", "gym", 5}, {"one", "pool", 5}},
		"two payments for one due date": {{"one", "gym", 5}, {"two", "gym", 5}},
	} {
		if got := left(matchedBefore(t, later, matches...)); got != want {
			t.Errorf("%s: %v can be spent, want %v", name, got, want)
		}
	}
}
