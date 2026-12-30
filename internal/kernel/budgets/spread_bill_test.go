// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Home allows $300 a month and sets $100 of it aside for the insurance, $1,200 every November. $150 a month goes
// to other things, so $50 is left of every month, the one with the bill included. The other $100 used to be left
// as well, and was given out a second time.
func TestWhatIsSetAsideForAYearlyBillIsNotLeftOver(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	house := func(t *testing.T, method budgets.Method, pooled bool) budgets.API {
		f := kerneltest.New(t)
		f.Clock.Set(day(time.December, 27))
		api := budgets.New(f.Kernel)
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(900000)})
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "insurance", Label: "Insurance", Amount: usd(-120000), Cadence: domain.CadenceYearly,
			NextDue: day(time.November, 20).AddDate(1, 0, 0), AccountID: "chk", CategoryID: "home", SmoothIntoBudgets: true})
		for m := time.January; m <= time.December; m++ {
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: m.String(), AccountID: "chk", CategoryID: "home", Date: day(m, 5), Desc: "Repairs", Amount: usd(-15000)})
		}
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bill", AccountID: "chk", CategoryID: "home", Date: day(time.November, 20), Desc: "Insurance", Payee: "Insurance", Amount: usd(-120000)})
		if _, err := api.SetMethod(t.Context(), method); err != nil {
			t.Fatal(err)
		}
		if _, err := api.SetPoolLeftover(t.Context(), pooled); err != nil {
			t.Fatal(err)
		}
		// After the method: a change of it lets budgets carry over from today on.
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "home", Name: "Home", CategoryID: "home", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly,
			Limit: usd(30000), EffectiveFrom: day(time.January, 1), RolloverStart: day(time.January, 1)})
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(100000)})
		kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: budgets.Shared, Scope: domain.ScopeShared, AccountID: "sav", TargetAmount: usd(500000)})
		return api
	}
	month := func(m time.Month) budgets.View { return budgets.View{From: day(m, 1), To: day(m+1, 0)} }

	t.Run("added to the next month's income", func(t *testing.T) {
		api := house(t, budgets.ZeroBased, true)
		for m := time.February; m <= time.November; m++ {
			got := page(t, api, month(m))
			row := line(t, got, "home")
			if row.SetAside != usd(10000) || row.LeftAfterTransfer() != usd(5000) || got.Opening.Amount.Amount != usd(5000) {
				t.Errorf("%s: set aside %v, left %v, the month %v, want $100, $50 and $50", m, row.SetAside, row.LeftAfterTransfer(), got.Opening.Amount.Amount)
			}
			closing, err := api.Closing(t.Context(), day(m, 1), "")
			if err != nil {
				t.Fatal(err)
			}
			if carried := page(t, api, month(m+1)).CarriedIn.Amount; closing.Left.Amount != usd(5000) || carried != usd(5000) {
				t.Errorf("%s: finishing it leaves %v and the next month gets %v, want $50", m, closing.Left.Amount, carried)
			}
		}
	})
	t.Run("kept in the budget", func(t *testing.T) {
		api := house(t, budgets.Envelope, false)
		for m := time.February; m <= time.December; m++ {
			if got, want := line(t, page(t, api, month(m)), "home").CarriedIn, usd(5000*int64(m-1)); got != want {
				t.Errorf("%s gets %v from the months before, want %v", m, got, want)
			}
		}
	})
	t.Run("moved to a goal", func(t *testing.T) {
		api := house(t, budgets.Simple, false)
		if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, BudgetIDs: []string{"home"}, GoalID: "trip"}); err != nil {
			t.Fatal(err)
		}
		if got := leftover(t, api, ""); got.Found != usd(5000) || got.Amount != usd(5000) {
			t.Errorf("November left %v to move, want $50", got.Found)
		}
	})
}
