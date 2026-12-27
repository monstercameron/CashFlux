// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

// It is 18 March, and $60 are entered for the 20th in a budget for each week that carries over what is left. They are
// not spent yet, so they are in no figure of the budget.
func TestAPaymentDatedAheadIsNotCarriedOver(t *testing.T) {
	now := utcOn(2026, 3, 18).Add(12 * time.Hour)
	b := domain.Budget{
		ID: "b1", Name: "Food", CategoryID: "food", Period: domain.PeriodWeekly,
		Limit: money.New(100_00, "USD"), Rollover: true,
		EffectiveFrom: utcOn(2026, 3, 1), RolloverStart: utcOn(2026, 3, 1),
	}
	txns := []domain.Transaction{
		{ID: "future", AccountID: "chk", CategoryID: "food", Date: utcOn(2026, 3, 20), Amount: money.New(-60_00, "USD")},
	}
	in := budgeting.ViewInput{
		Period:       budgeting.ResolveViewPeriod(utcOn(2026, 3, 15), utcOn(2026, 3, 22), now, time.Sunday, time.Time{}),
		Transactions: txns,
		Categories:   []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}},
		Rates:        currency.Rates{Base: "USD"},
		Base:         "USD",
	}
	v := budgeting.EvaluateViewBudget(b, in)
	if v.Status.Spent != v.Rollover.Current.Spend {
		t.Errorf("Status.Spent=%v but Rollover.Current.Spend=%v on Mar 18 with Mar 20 future txn", v.Status.Spent, v.Rollover.Current.Spend)
	}
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
		{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(5000_00, "USD")},
	}, nil, nil)
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Budgets, b); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Transactions, txns[0])
	}}); err != nil {
		t.Fatal(err)
	}
	cl, err := h.Budgets.Closing(t.Context(), utcOn(2026, 3, 18), "")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Left.Amount != money.New(400_00, "USD") {
		t.Errorf("March Closing on Mar 18 with future Mar 20 txn (-$60): Left = %v, want $400.00", cl.Left.Amount)
	}
	// Nor does it count in the week and the month that it is entered in, or in the year.
	page, err := h.Budgets.Page(t.Context(), budgets.View{From: utcOn(2026, 3, 1), To: utcOn(2026, 3, 31)})
	if err != nil {
		t.Fatal(err)
	}
	year, err := h.Budgets.Year(t.Context(), 2026, "")
	if err != nil {
		t.Fatal(err)
	}
	if none := money.Zero("USD"); page.Budgets[0].Spent != none || page.Spent.Amount != none || year.Spent != none {
		t.Errorf("spent %v, all together %v, in the year %v, want nothing", page.Budgets[0].Spent, page.Spent.Amount, year.Spent)
	}
}

// It is 18 March and the concert on 5 April is entered already. April has not begun, so nothing is spent in it: its
// budget, all budgets together and the year agree. On 5 April it counts.
func TestAMonthThatHasNotBegunSpentNothing(t *testing.T) {
	now := utcOn(2026, 3, 18).Add(12 * time.Hour)
	h, _, _ := openLoanApp(t, func() time.Time { return now }, []domain.Account{
		{ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(5000_00, "USD")},
	}, []domain.Transaction{{ID: "concert", AccountID: "chk", CategoryID: "fun", Date: utcOn(2026, 4, 5), Amount: money.New(-60_00, "USD")}}, nil)
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense}); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: money.New(100_00, "USD"), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, EffectiveFrom: utcOn(2026, 1, 1)})
	}}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		today time.Time
		spent int64
	}{{now, 0}, {utcOn(2026, 4, 4), 0}, {utcOn(2026, 4, 5), 60_00}} {
		now = test.today
		page, err := h.Budgets.Page(t.Context(), budgets.View{From: utcOn(2026, 4, 1), To: utcOn(2026, 4, 30)})
		if err != nil {
			t.Fatal(err)
		}
		year, err := h.Budgets.Year(t.Context(), 2026, "")
		if err != nil {
			t.Fatal(err)
		}
		want := money.New(test.spent, "USD")
		if page.Budgets[0].Spent != want || page.Spent.Amount != want || year.Months[3].Spent != want {
			t.Errorf("on %s: spent %v, all together %v, in the year %v, want %v", test.today.Format(time.DateOnly), page.Budgets[0].Spent, page.Spent.Amount, year.Months[3].Spent, want)
		}
	}
}
