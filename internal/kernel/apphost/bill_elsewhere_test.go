// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package apphost_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	atoms "github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// figure is a value that formulas, Studio and automations can use.
func (l *billLife) figure(name string) float64 {
	l.t.Helper()
	all, err := kernel.Query(l.t.Context(), l.host.Kernel, func(r kernel.Reader) (*atoms.Household, error) {
		return kernelread.Figures(r, atoms.MonthOf(l.now), "")
	})
	l.ok(kernel.Receipt{}, err)
	value, err := all.Value(name)
	l.ok(kernel.Receipt{}, err)
	return value.Float()
}

// limit is what a budget may spend from January on.
func (l *billLife) limit(id string, minor int64) {
	l.t.Helper()
	form, err := l.host.Budgets.Form(l.t.Context(), id, on2026(1, 1))
	l.ok(kernel.Receipt{}, err)
	form.Amount, form.Day = lifeUSD(minor), on2026(1, 1)
	l.ok(l.host.Budgets.Edit(l.t.Context(), budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}))
}

// A formula counts of a bill what Budgets counts of it.
func TestFormulasCountABillAsBudgetsDoes(t *testing.T) {
	jan, feb := time.January, time.February
	// $600.00 a year, due on February 20: $300.00 aside in January, and as much is to come in February. $640.00 were paid,
	// so $40.00 are spent.
	t.Run("a spread bill that was dearer", func(t *testing.T) {
		l := openLife(t, on2026(jan, 2), budgets.Simple, budgets.Monthly)
		l.spread("Insurance", 600_00, lifeYearly, on2026(feb, 20))
		l.on(feb, 20)
		l.pay("Insurance", on2026(feb, 20), 640_00)
		if got, want := l.month("Home", feb), (gone{40_00, 0, 0}); got != want {
			t.Fatalf("Budgets counts %v, by hand %v", got, want)
		}
		if got := l.figure("budget_home_spent"); got != 40 {
			t.Errorf("a formula has $%v as spent, by hand $40", got)
		}
	})
	// What was paid on the loan before its bill was removed is a payment of that bill.
	t.Run("a loan bill that was removed after its payment", func(t *testing.T) {
		l := openLife(t, on2026(jan, 2), budgets.Simple, budgets.Monthly)
		l.loanBill("Car", "Food", 1400_00, lifeMonthly, on2026(feb, 10), false)
		l.on(feb, 10)
		l.toLoan("f", 1400_00)
		before := l.figure("budget_food_spent")
		l.remove("Car")
		if got, want := l.month("Food", feb), (gone{0, 0, 1400_00}); got != want {
			t.Fatalf("Budgets counts %v, by hand %v", got, want)
		}
		if got := l.figure("budget_food_spent"); got != before || got != 1400 {
			t.Errorf("a formula has $%v as spent, and $%v before; by hand $1,400", got, before)
		}
	})
}

// $600.00 a year are due on February 20, and $655.00 were paid: $300.00 aside and $55.00 spent of $400.00. February was kept.
func TestTheGoodNewsCountABillAsBudgetsDoes(t *testing.T) {
	jan, feb, mar := time.January, time.February, time.March
	l := openLife(t, on2026(jan, 2), budgets.Simple, budgets.Monthly)
	l.limit("Home", 400_00)
	l.spread("Insurance", 600_00, lifeYearly, on2026(feb, 20))
	l.on(feb, 20)
	l.pay("Insurance", on2026(feb, 20), 655_00)
	l.on(mar, 5)
	if got, want := l.month("Home", feb), (gone{55_00, 300_00, 0}); got != want {
		t.Fatalf("Budgets counts %v, by hand %v", got, want)
	}
	wins, err := l.host.Notifications.Wins(t.Context())
	l.ok(kernel.Receipt{}, err)
	if !slices.ContainsFunc(wins, func(w notifications.Win) bool { return w.Kind == notifications.BudgetsKept && w.Count == 1 }) {
		t.Errorf("nobody says that the budget was kept: %+v", wins)
	}
}

// $600.00 a year are due on February 20, and $640.00 were paid: $340.00 of $300.00. In March, Food gives the $40.00 that February lacks.
func TestACoverCountsABillAsBudgetsDoes(t *testing.T) {
	jan, feb, mar := time.January, time.February, time.March
	l := openLife(t, on2026(jan, 2), budgets.Simple, budgets.Monthly)
	l.limit("Home", 300_00)
	l.ok(l.host.Kernel.Do(t.Context(), kernel.Command{Name: "test.cover", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		home, _, err := kernel.Get(tx, kernel.Budgets, "Home")
		if err != nil {
			return err
		}
		home.RecurringCover = &domain.RecurringCover{AmountFormula: "overspend", Sources: []domain.CoverShare{{BudgetID: "Food", Weight: 1}}}
		return kernel.Put(tx, kernel.Budgets, home)
	}}))
	l.spread("Insurance", 600_00, lifeYearly, on2026(feb, 20))
	l.on(feb, 20)
	l.pay("Insurance", on2026(feb, 20), 640_00)
	l.on(mar, 1)
	l.ok(l.host.Budgets.ApplyStandingCovers(t.Context()))
	page, err := l.host.Budgets.Page(t.Context(), budgets.View{From: on2026(feb, 1), To: on2026(feb, 28)})
	l.ok(kernel.Receipt{}, err)
	for _, line := range page.Budgets {
		if want := map[string]int64{"Home": 340_00, "Food": 4960_00}[line.ID]; line.Limit.Amount != want {
			t.Errorf("%s has %v in February, by hand %s", line.ID, line.Limit, lifeDollars(want))
		}
	}
}

// $1,200.00 a year are due on December 20, so January and February put $100.00 aside each. What a stop in March does with
// that money is named in March, and in no month before.
func TestABudgetNamesWhatAStoppedBillFreed(t *testing.T) {
	jan, feb, mar, dec := time.January, time.February, time.March, time.December
	for name, test := range map[string]struct {
		ahead bool
		want  int64
	}{
		"not paid":   {false, 200_00},
		"paid ahead": {true, -1000_00}, // $1,200.00 were paid, and only $200.00 of them will ever be put aside
	} {
		t.Run(name, func(t *testing.T) {
			l := openLife(t, on2026(jan, 2), budgets.Simple, budgets.Monthly)
			l.spread("Insurance", 1200_00, lifeYearly, on2026(dec, 20))
			if l.on(jan, 10); test.ahead {
				l.pay("Insurance", on2026(dec, 20), 1200_00)
			}
			l.on(mar, 10)
			l.remove("Insurance")
			for _, month := range []time.Month{jan, feb, mar} {
				why, err := l.host.Budgets.Why(t.Context(), "Home", on2026(month, 10))
				l.ok(kernel.Receipt{}, err)
				if month != mar {
					if len(why.Freed) != 0 {
						t.Errorf("%s names %+v", month, why.Freed)
					}
					continue
				}
				if len(why.Freed) != 1 || why.Freed[0].Name != "Insurance" || why.Freed[0].Amount != lifeUSD(test.want) {
					t.Errorf("March names %+v, by hand %d", why.Freed, test.want)
				}
			}
		})
	}
}
