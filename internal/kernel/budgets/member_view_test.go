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

// A member's view holds what is theirs and what is the household's: budgets, savings accounts, goals and what
// is put aside for bills. What Ben puts aside was asked of Ana as well.
func TestAMembersViewHoldsNothingOfTheOthers(t *testing.T) {
	owners := map[string]int64{"ana": 1, "ben": 10, budgets.Shared: 100, "": 1000}
	f, api := small(t)
	savePrefs(t, f, `{"budgetIncomeMode":"fixed","monthlyIncomeMinor":1000}`)
	for owner, units := range owners {
		name := owner + "'s"
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: name, Name: name, Kind: domain.KindExpense})
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: name, Name: name, CategoryID: name, OwnerID: owner, Period: domain.PeriodMonthly, Limit: usd(units * 100)})
		// March to September are seven months.
		kerneltest.Seed(t, f, kernel.Goals,
			domain.Goal{ID: "fund " + name, Name: name, OwnerID: owner, IsSinkingFund: true, CategoryID: name, TargetAmount: usd(units * 700), CurrentAmount: usd(0), TargetDate: date(time.September, 18)},
			domain.Goal{ID: "goal " + name, Name: name, OwnerID: owner, TargetAmount: usd(units * 700), CurrentAmount: usd(0), TargetDate: date(time.September, 18)})
	}
	for _, c := range []struct {
		member string
		units  int64
	}{{"", 1111}, {"ana", 1101}, {"ben", 1110}} {
		got := page(t, api, budgets.View{MemberID: c.member})
		if got.Planned.Amount.Amount != c.units*100 {
			t.Errorf("%q: the budgets come to %v", c.member, got.Planned.Amount)
		}
		everyone := page(t, api, budgets.View{})
		if share := everyone.Funds.Amount.Amount / 1111; share == 0 || got.Funds.Amount.Amount != c.units*share {
			t.Errorf("%q: put aside for bills %v of %v", c.member, got.Funds.Amount, everyone.Funds.Amount)
		}
		if share := everyone.Goals.Amount.Amount / 1111; share == 0 || got.Goals.Amount.Amount != c.units*share {
			t.Errorf("%q: goals %v of %v", c.member, got.Goals.Amount, everyone.Goals.Amount)
		}
	}
}
