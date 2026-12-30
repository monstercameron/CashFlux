// SPDX-License-Identifier: MIT

package bills

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The item that pays a loan is moved into the next month. The statement of the loan still has its old
// day, and the two are one payment: it counts once, on the new day, and in no other month.
func TestAMovedPaymentOfALoanCountsOnce(t *testing.T) {
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	loan := []domain.Account{{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 28, MinPayment: money.New(9900, "USD")}}
	pays := domain.Recurring{ID: "pay", Label: "Pay the loan", Amount: money.New(-9900, "USD"), Cadence: domain.CadenceMonthly, NextDue: on(3, 28)}
	pays = pays.Move(on(3, 28), on(4, 2))
	open := func(string, time.Time) (bool, error) { return false, nil }
	for _, c := range []struct {
		from, until time.Time
		want        []time.Time
	}{
		{on(3, 18), on(3, 31), nil},
		{on(4, 1), on(4, 30), []time.Time{on(4, 2), on(4, 28)}},
		{on(3, 18), on(4, 30), []time.Time{on(4, 2), on(4, 28)}},
	} {
		list, err := Outstanding(loan, []domain.Recurring{pays}, open, c.from, c.until, currency.Rates{})
		if err != nil || len(list) != len(c.want) {
			t.Fatalf("from %s to %s: %+v, %v", c.from.Format("Jan 2"), c.until.Format("Jan 2"), list, err)
		}
		for i, b := range list {
			if !b.DueDate.Equal(c.want[i]) || b.AccountID != "recurring:pay" {
				t.Errorf("%+v", b)
			}
		}
	}
	next := UpcomingAll(loan, []domain.Recurring{pays}, on(3, 18), currency.Rates{})
	if len(next) != 1 || !next[0].DueDate.Equal(on(4, 2)) || !next[0].Named().Equal(on(3, 28)) || next[0].AnchorAccountID != "loan" {
		t.Errorf("next: %+v", next)
	}
	// Once the new day has passed it is late, still under its name.
	settled := func(_ string, due time.Time) (bool, error) { return due.Equal(on(3, 28)), nil }
	for paid, want := range map[bool]int{false: 1, true: 0} {
		ask := open
		if paid {
			ask = settled
		}
		if list, err := Outstanding(nil, []domain.Recurring{pays}, ask, on(4, 5), on(4, 20), currency.Rates{}); err != nil || len(list) != want || want == 1 && list[0].DaysUntil != -3 {
			t.Errorf("paid %v: %+v, %v", paid, list, err)
		}
	}
}
