// SPDX-License-Identifier: MIT

package repay

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The credit score asks for the payments of a card without a household that remembers. Which of the bills pays which debt
// was worked out again then for every month of the history.
func TestTheHistoryOfADebtLooksForItsBillsOnce(t *testing.T) {
	today := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	card := domain.Account{ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 15, MinPayment: money.New(50_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed}
	var rows []domain.Transaction
	for month := range 60 {
		rows = append(rows, domain.Transaction{ID: fmt.Sprintf("p%02d", month), AccountID: "card", TransferAccountID: "checking", Date: time.Date(2022, time.Month(1+month), 14, 0, 0, 0, 0, time.UTC), Amount: money.New(50_00, "USD")})
	}
	var items []domain.Recurring
	for i := range 40 {
		items = append(items, domain.Recurring{ID: fmt.Sprintf("bill%02d", i), Label: fmt.Sprintf("Bill %d", i), Cadence: domain.CadenceMonthly, NextDue: time.Date(2027, 1, 1+i%28, 0, 0, 0, 0, time.UTC), Amount: money.New(-int64(10_00+i), "USD")})
	}
	home := household(today, -900_00, nil, rows, items, card)
	work := func(home func() Household) float64 {
		return testing.AllocsPerRun(5, func() {
			payments, err := home().Payments(card)
			if err != nil {
				t.Fatal(err)
			}
			if due, err := payments.On(time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)); err != nil || due.Verdict != Paid {
				t.Fatalf("November is %v (%v), want paid", due.Verdict, err)
			}
		})
	}
	plain, remembering := work(func() Household { return home }), work(home.Remembering)
	if plain > remembering*1.1 {
		t.Errorf("%v allocations, and %v for a household that remembers", plain, remembering)
	}
}
