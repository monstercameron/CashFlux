// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

// listed is what Bills lists of the loan "home" until the end of April, from which Home, Planning and the notifications
// read it as well: day, state and dollars.
func listed(t *testing.T, h *Host, now time.Time) string {
	t.Helper()
	out, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (string, error) {
		book, err := dues.Read(r, now)
		if err != nil {
			return "", err
		}
		list, err := book.Listed(utcOn(2026, 4, 30))
		out := ""
		for _, due := range list {
			out += fmt.Sprintf("%s %s %d, ", due.Day.Format("01-02"), due.State, due.Amount.Amount/100)
		}
		return out, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A loan of $400.00 a month with $50.00 for taxes was confirmed on February 15, and nothing was paid in March. Loans said in
// April that April was paid with $150.00 and $250.00, and the books gave the first part to March, so that no taxes were booked
// at all. What is due after the confirmed balance is open until something pays it, on the pages as in the books.
func TestWhatIsDueAfterAConfirmedBalanceIsOpen(t *testing.T) {
	type step struct {
		day    time.Time
		pays   int64 // or zero to confirm what is owed
		listed string
		next   string // on Loans and on Debt
		taxes  int64
	}
	april := func(day int) time.Time { return utcOn(2026, 4, day) }
	first := step{april(3), 150_00, "03-15 waiting -250, 04-15 open -400, ", "03-15 250", 0}
	for name, steps := range map[string][]step{
		"the rest comes in time for March": {first,
			{april(14), 250_00, "04-15 open -400, ", "04-15 400", 50_00},
			{april(15), 400_00, "", "05-15 400", 100_00}},
		"the rest comes when April is due": {first, // what is left of March is part of the next bill
			{april(15), 250_00, "04-15 open -150, ", "04-15 150", 0},
			{april(20), 150_00, "", "05-15 400", 50_00}},
		"confirmed again, March is over": {first,
			{april(5), 0, "04-15 open -400, ", "04-15 400", 0},
			{april(14), 400_00, "", "05-15 400", 50_00}},
		"confirming moves no payment": {
			{april(3), 400_00, "04-15 open -400, ", "04-15 400", 50_00},
			{april(15), 400_00, "", "05-15 400", 100_00},
			{april(28), 0, "", "05-15 400", 100_00}},
		"confirmed and nothing paid": {
			{april(3), 0, "04-15 open -400, ", "04-15 400", 0},
			{april(10), 400_00, "", "05-15 400", 50_00}},
	} {
		t.Run(name, func(t *testing.T) {
			h, now := familyLoan(t, 6, 6, utcOn(2026, 4, 1), func(a *domain.Account) { a.PaymentIncludes = new(money.New(50_00, "USD")) })
			*now = utcOn(2026, 3, 25).Add(12 * time.Hour)
			if got := listed(t, h, *now); got != "04-15 open -400, " { // nobody ever told the app of a payment
				t.Errorf("before the first payment %q is listed", got)
			}
			for _, step := range steps {
				*now = step.day.Add(12 * time.Hour)
				if step.pays > 0 {
					payPart(t, h, "on "+step.day.Format(time.DateOnly), step.day, step.pays)
				} else if _, err := h.Accounts.ConfirmBalances(t.Context(), "home"); err != nil {
					t.Fatal(err)
				}
				at := step.day.Format(time.DateOnly)
				if got := listed(t, h, *now); got != step.listed {
					t.Errorf("%s: %q is listed, want %q", at, got, step.listed)
				}
				detail, err := h.Debt.Detail(t.Context(), "home", debt.View{})
				if err != nil {
					t.Fatal(err)
				}
				next := loanPage(t, h).Loan.Next
				for page, got := range map[string]string{
					"Loans": fmt.Sprintf("%s %d", next.Day.Format("01-02"), next.ToPay().Amount/100),
					"Debt":  fmt.Sprintf("%s %d", detail.Next.Day.Format("01-02"), (detail.Next.Amount.Amount+detail.Next.Includes.Amount)/100),
				} {
					if got != step.next {
						t.Errorf("%s: %s says %s is next, want %s", at, page, got, step.next)
					}
				}
				if _, taxes := bookedShares(t, h); taxes != step.taxes {
					t.Errorf("%s: %d of taxes are booked, want %d", at, taxes, step.taxes)
				}
			}
		})
	}
}
