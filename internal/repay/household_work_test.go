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

// Every month of every debt asks which bill stands for its payment. A household that remembers went through all bills
// for each of them, and that was half of what the page of accounts worked out.
func TestAHouseholdFindsTheBillOfADebtOnce(t *testing.T) {
	today := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	debt := func(id string, minor int64) domain.Account {
		return domain.Account{ID: id, Name: id, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", DueDayOfMonth: 15, MinPayment: money.New(minor, "USD"), LiabilitySign: domain.LiabilityNegativeOwed}
	}
	bill := func(id string, minor int64) domain.Recurring {
		return domain.Recurring{ID: id, Label: "Water", Cadence: domain.CadenceMonthly, NextDue: time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(-minor, "USD")}
	}
	first, second, third := debt("a", 50_00), debt("b", 50_00), debt("c", 50_00)
	plain := household(today, -900_00, nil, nil, []domain.Recurring{bill("y", 50_00), bill("x", 50_00), bill("w", 70_00)}, first, second, third)
	home := plain.Remembering()
	dearer := first
	dearer.MinPayment = money.New(70_00, "USD")
	for range 2 {
		for _, c := range []struct {
			debt domain.Account
			want string
		}{{first, "x"}, {second, "y"}, {third, ""}, {dearer, "w"}} {
			if item, ok := home.Item(c.debt); item.ID != c.want || ok != (c.want != "") {
				t.Errorf("%s with %v has the bill %q, want %q", c.debt.ID, c.debt.MinPayment, item.ID, c.want)
			}
		}
	}
	// Nobody goes through the bills a second time: the place that is remembered is the answer.
	for key := range home.cache.standIns {
		home.cache.standIns[key] = 2
	}
	if item, _ := home.Item(second); item.ID != "w" {
		t.Errorf("the bill of the second debt was looked for again, and is %q", item.ID)
	}
}
