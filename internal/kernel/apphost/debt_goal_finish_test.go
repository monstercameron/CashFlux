// SPDX-License-Identifier: MIT

package apphost_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A person puts $500.00 a month toward a loan with a bill of $300.00. When the bill of this month is paid, $200.00 are
// still asked for. Goals ends the plan in the last month in which Budgets and Planning ask for money, and not one later.
func TestAGoalForALoanEndsWhenBudgetsStopsAsking(t *testing.T) {
	for _, owed := range []int64{90000, 100000, 110000, 123456, 150000, 169999, 170000, 180000} {
		f := kerneltest.New(t)
		f.Clock.Set(time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC))
		usd := func(n int64) money.Money { return money.New(n, "USD") }
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(900000)},
			domain.Account{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD",
				OpeningBalance: usd(-owed - 30000), DueDayOfMonth: 10, MinPayment: usd(30000)})
		paid := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "out", AccountID: "checking", TransferAccountID: "car", Date: paid, Amount: usd(-30000)},
			domain.Transaction{ID: "in", AccountID: "car", TransferAccountID: "checking", Date: paid, Amount: usd(30000)})
		kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "payoff", Name: "Pay off the car", OwnerID: domain.GroupOwnerID, AccountID: "car",
			CreatedAt: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), TargetAmount: usd(owed + 30000), MonthlyContribution: usd(50000)})

		last, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
			book, err := saving.Read(r, f.Clock.Now())
			if err != nil {
				return 0, err
			}
			ahead, err := goalplan.Ahead(book.Goals, book.Rates, book.Today, 24)
			last := -1
			for month, asks := range ahead["payoff"] {
				if asks > 0 {
					last = month
				}
			}
			return last, err
		})
		if err != nil {
			t.Fatal(err)
		}
		area := goals.New(f.Kernel)
		got, err := area.Goal(t.Context(), "payoff")
		if err != nil {
			t.Fatal(err)
		}
		asked := dateutil.AddMonths(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), last)
		// The bill alone can pay the rest a month after the last amount of the goal itself.
		if got.Finish.Before(asked) || got.Finish.After(finishOf(owed)) {
			t.Errorf("%d owed: Goals ends %s, the last amount is asked for in %s and the plan pays it off in %s", owed,
				got.Finish.Format("Jan 2006"), asked.Format("Jan 2006"), finishOf(owed).Format("Jan 2006"))
		}
		// The same amount tried again changes nothing.
		extra := usd(20000)
		same, err := area.Outcome(t.Context(), goals.OutcomeAsk{GoalID: "payoff", Extra: &extra})
		if err != nil || same.Kind != goals.Same || !same.Finish.Equal(got.Finish) {
			t.Errorf("%d owed: the saved amount tried again: %+v, %v", owed, same, err)
		}
		// A cent more is never later, and a cent less never sooner.
		for _, by := range []int64{-1, 1} {
			extra := usd(20000 + by)
			out, err := area.Outcome(t.Context(), goals.OutcomeAsk{GoalID: "payoff", Extra: &extra})
			if err != nil || by > 0 && out.Finish.After(got.Finish) || by < 0 && out.Finish.Before(got.Finish) {
				t.Errorf("%d owed, %+d: %+v, %v", owed, by, out, err)
			}
		}
	}
}

// finishOf plays the plan by hand: $200.00 this month, and $500.00 in every later one. The loan has no interest.
func finishOf(owed int64) time.Time {
	month := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	for owed -= 20000; owed > 0; owed -= 50000 {
		month = dateutil.AddMonths(month, 1)
	}
	return month
}
