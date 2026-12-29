// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A budget that carries over what is left has a loan of another currency in it that charges interest, and a bill for it. What is kept from one
// question to the next never changes an answer: with other entries, bills, accounts, rates, weeks or another day it is found out anew.
func TestWhatWasFollowedIsForgottenWithOtherFigures(t *testing.T) {
	on := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
	euros := func(n int64) money.Money { return money.New(n, "EUR") }
	rate := func(text string) currency.Rates {
		r, err := money.ParseRate(text)
		if err != nil {
			t.Fatal(err)
		}
		return currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": r}}
	}
	b := domain.Budget{ID: "b", CategoryID: "debt", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Period: domain.PeriodWeekly, Limit: money.New(300_00, "USD"), Rollover: true, RolloverStart: on(1, 1), EffectiveFrom: on(1, 1)}
	var rows []domain.Transaction
	for m := time.January; m <= time.June; m++ {
		rows = append(rows, domain.Transaction{ID: fmt.Sprint("charge", m), AccountID: "loan", CategoryID: "debt", Payee: "Interest", Date: on(m, 3), Amount: euros(-30_00)})
		if m%2 == 0 {
			rows = append(rows, domain.Transaction{ID: fmt.Sprint("out", m), AccountID: "chk", TransferAccountID: "loan", Date: on(m, 20), Amount: euros(-200_00)},
				domain.Transaction{ID: fmt.Sprint("in", m), AccountID: "loan", TransferAccountID: "chk", Date: on(m, 20), Amount: euros(200_00)})
		}
	}
	figures := func() ViewInput {
		return ViewInput{Transactions: rows, Base: "USD", Rates: rate("1.25"), Period: ViewPeriod{Anchor: on(6, 24), Now: on(6, 24)},
			Accounts:  []domain.Account{{ID: "chk", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "EUR"}, {ID: "loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "EUR"}},
			Recurring: []domain.Recurring{{ID: "bill", CategoryID: "debt", AccountID: "chk", PaysAccountID: "loan", Amount: euros(-100_00), Cadence: domain.CadenceMonthly, NextDue: on(1, 20)}}}
	}
	shared, seen := new(Followed), map[int64]bool{}
	for name, change := range map[string]func(in *ViewInput){
		"the same":       func(*ViewInput) {},
		"an entry less":  func(in *ViewInput) { in.Transactions = rows[:len(rows)-3] },
		"a changed one":  func(in *ViewInput) { in.Transactions = slices.Clone(rows); in.Transactions[0].Amount = euros(-90_00) },
		"another bill":   func(in *ViewInput) { in.Recurring[0].CategoryID = "other" },
		"a card":         func(in *ViewInput) { in.Accounts[1].Type = domain.TypeCreditCard },
		"another rate":   func(in *ViewInput) { in.Rates = rate("1.5") },
		"an earlier day": func(in *ViewInput) { in.Period.Now, in.Period.Anchor = on(4, 10), on(4, 10) },
		"other weeks":    func(in *ViewInput) { in.Period.WeekStart = time.Thursday },
	} {
		in := figures()
		change(&in)
		want := EvaluateViewBudget(b, in)
		in.Followed = shared
		for range 2 {
			got := EvaluateViewBudget(b, in)
			if got.Error != nil || got.Status.Limit != want.Status.Limit || got.Status.Spent != want.Status.Spent || got.Committed.PaidByTransfer != want.Committed.PaidByTransfer {
				t.Errorf("%s: %v allowed, %v spent and %v paid, want %v, %v and %v: %v", name, got.Status.Limit, got.Status.Spent, got.Committed.PaidByTransfer, want.Status.Limit, want.Status.Spent, want.Committed.PaidByTransfer, got.Error)
			}
		}
		seen[want.Status.Limit.Amount] = true
	}
	if len(seen) < 5 {
		t.Errorf("the changes make too little difference: %v", seen)
	}
	empty := EvaluateViewBudget(b, ViewInput{Base: "USD", Followed: new(Followed), Period: ViewPeriod{Anchor: on(6, 24), Now: on(6, 24)}})
	if empty.Error != nil {
		t.Error(empty.Error)
	}
}
