// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

func loaning(t *testing.T) *undoing {
	u := newUndoing(t)
	u.account("loan", "Car loan", domain.TypeLoan, 10_000_00)
	u.done(u.editAccount("loan", func(e *accounts.Edit) {
		apr := 12.0 // a yearly rate in percent, as forms have it
		e.APR, e.MinPayment = &apr, money.New(500_00, "USD")
	}))
	return u
}

// loanBooks is what stands on the loan, by day.
func (u *undoing) loanBooks() string {
	u.t.Helper()
	var out []string
	for _, t := range u.app.Transactions() {
		if t.AccountID == "loan" {
			out = append(out, fmt.Sprintf("%s %q %d", t.Date.Format("01-02"), t.Desc, t.Amount.Amount))
		}
	}
	slices.Sort(out)
	return fmt.Sprint(out)
}

func (u *undoing) payLoan(id string, month time.Month, day int) kernel.Receipt {
	u.t.Helper()
	if on := time.Date(2026, month, day, 18, 0, 0, 0, u.now.Location()); on.After(u.now) {
		u.now = on
	}
	moved, err := u.h.Accounts.Transfer(u.ctx, accounts.Transfer{ID: id, FromAccountID: "a", ToAccountID: "loan", Amount: dollars(500_00), Day: time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)})
	return u.done(moved.Receipt, err)
}

// removeLoanPayment removes the payment of a day by hand, with its other side.
func (u *undoing) removeLoanPayment(month time.Month, day int) kernel.Receipt {
	u.t.Helper()
	for _, t := range u.app.Transactions() {
		if t.AccountID == "loan" && t.IsTransfer() && t.Date.Month() == month && t.Date.Day() == day {
			refs, err := u.h.Transactions.Refs(u.ctx, []string{t.ID})
			u.ok(err)
			return u.done(u.h.Transactions.Remove(u.ctx, refs))
		}
	}
	u.t.Fatal("there is no such payment")
	return kernel.Receipt{}
}

// The interest of a loan depends on the payments before it. Undoing an older one leaves the books as they are
// when somebody removes that payment, or adds it, by hand.
func TestUndoOfAnOlderLoanPaymentLeavesTheRightInterest(t *testing.T) {
	apr := func(rate float64) func(u *undoing) kernel.Receipt { // a yearly rate in percent, as forms have it
		return func(u *undoing) kernel.Receipt {
			return u.done(u.editAccount("loan", func(e *accounts.Edit) { e.APR, e.RateKind = &rate, accounts.RateWasWrong }))
		}
	}
	for _, test := range []struct {
		name          string
		first         func(u *undoing)
		change        func(u *undoing) kernel.Receipt
		later, byHand func(u *undoing)
	}{
		{"a payment of an earlier month", nil,
			func(u *undoing) kernel.Receipt { return u.payLoan("one", time.May, 5) },
			func(u *undoing) { u.payLoan("two", time.June, 5) },
			func(u *undoing) { u.removeLoanPayment(time.May, 5) }},
		{"the first payment of a month with two", nil,
			func(u *undoing) kernel.Receipt { return u.payLoan("one", time.June, 5) },
			func(u *undoing) { u.payLoan("two", time.June, 20) },
			func(u *undoing) { u.removeLoanPayment(time.June, 5) }},
		{"the removal of an earlier payment", func(u *undoing) { u.payLoan("one", time.May, 5) },
			func(u *undoing) kernel.Receipt { return u.removeLoanPayment(time.May, 5) },
			func(u *undoing) { u.payLoan("two", time.June, 5) },
			func(u *undoing) { u.payLoan("again", time.May, 5) }},
		{"the removal of the second payment of a month without one now", func(u *undoing) {
			u.payLoan("one", time.June, 5)
			u.payLoan("two", time.June, 20)
		}, func(u *undoing) kernel.Receipt { return u.removeLoanPayment(time.June, 20) },
			func(u *undoing) { u.removeLoanPayment(time.June, 5) },
			func(u *undoing) { u.payLoan("again", time.June, 20) }},
		{"another rate", nil, apr(24), func(u *undoing) { u.payLoan("two", time.June, 5) },
			func(u *undoing) { apr(12)(u) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			start := func() (*undoing, kernel.Receipt) {
				u := loaning(t)
				if test.first != nil {
					test.first(u)
				}
				change := test.change(u)
				test.later(u)
				return u, change
			}
			hand, _ := start()
			test.byHand(hand)
			u, change := start()
			before := u.loanBooks()
			if got := u.undo(change.EntryID); got != "" {
				t.Fatalf("refused for %q", got)
			}
			if got, want := u.loanBooks(), hand.loanBooks(); got != want {
				t.Errorf("after the undo\n%s\nand by hand\n%s", got, want)
			}
			if got := u.undo(change.EntryID); got != "" || u.loanBooks() != before {
				t.Errorf("putting it back: %q\n%s\nwant\n%s", got, u.loanBooks(), before)
			}
		})
	}
}
