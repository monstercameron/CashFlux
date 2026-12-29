// SPDX-License-Identifier: MIT

package repay

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The payments of a debt are looked at once more for each day on which one of its bills stopped, and not for any other bill.
func TestOnlyTheBillsOfADebtDivideItsTime(t *testing.T) {
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	loan := domain.Account{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", DueDayOfMonth: 10, MinPayment: usd(300_00)}
	bill := func(id, pays string, minor int64) domain.Recurring {
		return domain.Recurring{ID: id, Label: "Bill " + id, Amount: usd(-minor), Cadence: domain.CadenceMonthly, NextDue: on(3, 10), PaysAccountID: pays, CancelledOn: on(3, 15)}
	}
	noDebt := bill("said", "", 300_00)
	noDebt.PaysNoDebt = true
	for name, tt := range map[string]struct {
		stopped domain.Recurring
		runs    int
	}{
		"linked to it":                    {bill("a", "loan", 100_00), 2},
		"as large as its payment":         {bill("b", "", 300_00), 2},
		"another bill":                    {bill("c", "", 12_00), 1},
		"linked to another debt":          {bill("d", "card", 300_00), 1},
		"somebody said that it pays none": {noDebt, 1},
	} {
		h := Household{Accounts: []domain.Account{loan, {ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD"}},
			Items: []domain.Recurring{tt.stopped}, Today: on(5, 5)}
		if got := h.runsOf(loan); len(got) != tt.runs {
			t.Errorf("%s: %d times, want %d", name, len(got), tt.runs)
		}
	}
}
