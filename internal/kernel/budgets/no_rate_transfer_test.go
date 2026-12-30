// SPDX-License-Identifier: MIT

package budgets_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The $620 payment of a car is made from an account in francs, which have no exchange rate. $620 arrived, so the
// budget counts those. When the debt is in francs too, nobody knows what the payment was: the budget has no
// figures and names the francs, on its page and in the year, and the other budgets keep theirs.
func TestATransferWithoutARateThatPaysABill(t *testing.T) {
	for name, test := range map[string]struct {
		arrives money.Money
		known   bool
	}{
		"dollars arrive": {usd(62000), true},
		"francs arrive":  {money.New(50000, "CHF"), false},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			api := budgets.New(f.Kernel)
			kerneltest.Seed(t, f, kernel.Accounts,
				domain.Account{ID: "francs", Name: "Francs", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "CHF", OwnerID: budgets.Shared},
				domain.Account{ID: "car", Name: "Car loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: test.arrives.Currency, OwnerID: budgets.Shared, OpeningBalance: money.New(-900000, test.arrives.Currency)})
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "transport", Name: "Transport", Kind: domain.KindExpense}, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
			kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "car", Label: "Car", Amount: usd(-62000), CategoryID: "transport", AccountID: "francs", PaysAccountID: "car", Cadence: domain.CadenceMonthly, NextDue: date(time.April, 10)})
			budget := func(id string) domain.Budget {
				return domain.Budget{ID: id, Name: id, CategoryID: id, OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(100000), EffectiveFrom: date(time.January, 1)}
			}
			kerneltest.Seed(t, f, kernel.Budgets, budget("food"), budget("transport"))
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "out", AccountID: "francs", TransferAccountID: "car", Date: date(time.March, 10), Amount: money.New(-50000, "CHF")},
				domain.Transaction{ID: "in", AccountID: "car", TransferAccountID: "francs", Date: date(time.March, 10), Amount: test.arrives})
			billsPaid(t, f)

			got := page(t, api, monthView(time.March, ""))
			for _, line := range got.Budgets {
				unknown := line.ID == "transport" && !test.known
				if (line.State == budgets.Unavailable) != unknown || unknown != slices.Contains(line.Missing, "CHF") {
					t.Errorf("%s is %s and misses %v", line.ID, line.State, line.Missing)
				}
				if line.ID == "transport" && test.known && (line.PaidByTransfer != usd(62000) || line.Free != usd(38000)) {
					t.Errorf("transport has %v paid and %v free, want $620 and $380", line.PaidByTransfer, line.Free)
				}
			}
			if test.known && got.Whole != nil && got.Whole.PaidByTransfer != usd(62000) {
				t.Errorf("all budgets have %v of paid bills, want $620", got.Whole.PaidByTransfer)
			}

			year, err := api.Year(t.Context(), 2026, "")
			if err != nil {
				t.Fatal(err)
			}
			if out := slices.Contains(year.LeftOut, "transport"); out == test.known || len(year.Budgets) != 2 {
				t.Errorf("the year leaves out %v and has %d budgets", year.LeftOut, len(year.Budgets))
			}
			for _, line := range year.Budgets {
				if line.ID != "transport" {
					continue
				}
				if want := usd(62000); test.known && line.Spent != want {
					t.Errorf("transport spent %v in the year, want %v", line.Spent, want)
				}
				if !test.known && !slices.Equal(line.Missing, []string{"CHF"}) {
					t.Errorf("transport misses %v in the year, want francs", line.Missing)
				}
			}
			if want := map[bool]money.Money{true: usd(62000), false: usd(0)}[test.known]; year.Months[2].Spent != want {
				t.Errorf("all budgets spent %v in March, want %v", year.Months[2].Spent, want)
			}
		})
	}
}

// A goal has an entry in francs in the account that $300 arrived in. How much of them waits is not known, so
// nothing waits and the francs are named.
func TestWaitingSavingWithAGoalEntryWithoutARate(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, MonthlySavings: usd(30000)})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: budgets.Shared, Scope: domain.ScopeShared, AccountID: "sav", TargetAmount: usd(500000), MonthlyContribution: usd(50000),
		Contributions: []domain.GoalContribution{{ID: "c", AccountID: "sav", At: date(time.March, 5), Amount: money.New(10000, "CHF")}}})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "in", AccountID: "sav", Date: date(time.March, 5), Amount: usd(30000)})
	got := page(t, budgets.New(f.Kernel), monthView(time.March, "")).Waiting
	if !got.Amount.IsZero() || !slices.Equal(got.Missing, []string{"CHF"}) {
		t.Errorf("waiting is %+v, want the francs named", got)
	}
}
