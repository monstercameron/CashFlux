// SPDX-License-Identifier: MIT

package apphost

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

// These are the faults that the random households with debts (randomtest) found, each as the smallest one that has it.

func monthlyBill(id string, amount int64, first time.Time) domain.Recurring {
	return debtBill(id, "Bill "+id, amount, domain.CadenceMonthly, first, "car")
}

// taxed is a loan of $20,000.00 at 6 % that asks for so much on the 14th, $200.00 of it for taxes, and a bill of so much.
func taxed(t *testing.T, payment, bill int64, itself bool) *debtHome {
	t.Helper()
	loan, taxes := carLoan("car", 20_000_00, payment, 6, 14), dollars(200_00)
	loan.PaymentIncludes = &taxes
	item := monthlyBill("a", bill, onDay(2026, 3, 14))
	item.Autopost, item.CreatedAt = itself, onDay(2026, 3, 1)
	return newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), loan}, Recurring: []domain.Recurring{item}})
}

// The app books March and April by itself next to payments by hand, and that is undone at once. Every entry is as it was:
// the due dates are left to the household now, and the money by hand was not for them when it came.
func TestUndoOfWhatTheAppBooksLeavesTheTaxes(t *testing.T) {
	for payment, sent := range map[int64][]int64{1_700_00: {1_200_00, 750_00}, 1_300_00: {750_00, 750_00}} {
		c := taxed(t, payment, 1_500_00, true)
		c.on(onDay(2026, 3, 20)).send("chk", "car", dollars(sent[0]), onDay(2026, 3, 20))
		c.on(onDay(2026, 4, 14)).send("chk", "car", dollars(sent[1]), onDay(2026, 4, 14))
		c.on(onDay(2026, 4, 22))
		before := c.book("car")
		posted, err := c.h.Recurring.PostDue(t.Context())
		c.must(err)
		_, err = c.h.Kernel.Undo(t.Context(), posted.Receipt)
		c.must(err)
		if after := c.book("car"); posted.Count == 0 || before != after {
			t.Errorf("%d were booked. Before:\n%s\nand after Undo:\n%s", posted.Count, before, after)
		}
	}
}

// $1,500.00 and $1,300.00 came on March 3, and the first one has the taxes of March. When it is removed, nothing that is left
// pays March, and the smaller one does not get its entry.
func TestAnotherPaymentOfTheDayDoesNotInheritTheTaxes(t *testing.T) {
	c := taxed(t, 1_500_00, 50_00, false)
	first := c.on(onDay(2026, 3, 3)).send("chk", "car", dollars(1_500_00), onDay(2026, 3, 3))
	c.send("chk", "car", dollars(1_300_00), onDay(2026, 3, 3))
	c.on(onDay(2026, 4, 23)).send("chk", "car", dollars(1_300_00), onDay(2026, 4, 23))
	taxes := func() (out []string) {
		for _, row := range c.rows() {
			if strings.HasPrefix(row.ID, repay.IncludedPrefix) {
				out = append(out, row.Date.Format("01-02"))
			}
		}
		return out
	}
	if got := taxes(); len(got) == 0 || got[0] != "03-03" {
		t.Fatalf("taxes on %v", got)
	}
	for _, row := range c.rows() {
		if row.Amount.Abs().Amount == 1_500_00 && row.AccountID == "car" {
			_, err := c.h.Transactions.Remove(t.Context(), []transactions.Ref{refTo(t, c.h, row.ID)})
			c.must(err)
		}
	}
	if got := taxes(); len(got) != 0 {
		t.Errorf("%v: taxes on %v:\n%s", first.EntryID, got, c.book("car"))
	}
}
