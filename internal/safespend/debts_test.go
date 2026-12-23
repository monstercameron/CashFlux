// SPDX-License-Identifier: MIT

package safespend

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// owingCar is the household with a car loan of $1,200, and a goal to pay it off by the end of June.
// That is $300 a month.
func owingCar(minimum int64) Household {
	h := household()
	h.Accounts = append(h.Accounts, domain.Account{ID: "car", Name: "Car loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD",
		LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: usd(-120000), DueDayOfMonth: 25, MinPayment: usd(minimum)})
	h.Goals = []domain.Goal{carGoal("payoff")}
	return h
}

func carGoal(id string) domain.Goal {
	goal := aim(id, 120000, march(18).AddDate(0, 3, 12))
	goal.AccountID, goal.CreatedAt = "car", march(1)
	return goal
}

// A payment to a debt is not asked for once as a bill, once as a transfer and once more for the goal
// that pays the same debt off (#734).
func TestAGoalForADebtAsksForThePaymentOnce(t *testing.T) {
	transfer := func(amount int64) []domain.Earmark {
		return []domain.Earmark{entry("e", "checking", "car", amount)}
	}
	other := carGoal("another")
	other.TargetDate = march(18).AddDate(0, 0, 30) // two months: $600
	paid := []domain.Transaction{{ID: "p", AccountID: "car", Date: march(10), Amount: usd(30000)}, {ID: "q", AccountID: "checking", Date: march(10), Amount: usd(-30000)}}
	for name, c := range map[string]struct {
		change              func(*Household)
		minimum             int64
		bills, goals, waits int64
	}{
		"no bill":                       {nil, 0, 0, 30000, 0},
		"the bill pays some of it":      {nil, 20000, 20000, 10000, 0},
		"the bill pays all of it":       {nil, 45000, 45000, 0, 0},
		"a transfer was decided on":     {func(h *Household) { h.Earmarks = transfer(25000) }, 0, 0, 5000, 25000},
		"two goals for the same debt":   {func(h *Household) { h.Goals = append(h.Goals, other) }, 0, 0, 60000, 0},
		"the payment was made":          {func(h *Household) { h.Transactions = paid }, 0, 0, 0, 0},
		"a goal that was put away":      {func(h *Household) { h.Goals[0].Archived = true }, 0, 0, 0, 0},
		"it is the goal of nobody here": {func(h *Household) { h.Asks = func(domain.Goal) bool { return false } }, 0, 0, 0, 0},
	} {
		h := owingCar(c.minimum)
		if c.change != nil {
			c.change(&h)
		}
		a := answer(t, h)
		if a.Bills+a.Late != c.bills || a.Goals != c.goals || a.Planned != c.waits || a.Aside != 0 {
			t.Errorf("%s: bills %d, goals %d, transfers %d; want %d, %d, %d", name, a.Bills+a.Late, a.Goals, a.Planned, c.bills, c.goals, c.waits)
		}
	}
}

func TestPaymentsToADebtThatCannotBeCounted(t *testing.T) {
	h := owingCar(0)
	francs := entry("e", "checking", "car", 0)
	francs.Amount = in("CHF", 25000)
	h.Earmarks = []domain.Earmark{francs}
	all, err := h.Saving(Owed{})
	if err != nil || all[0].Needs != usd(30000) {
		t.Errorf("what has no rate is left out: %+v, %v", all, err)
	}
	h.Earmarks = []domain.Earmark{entry("e", "checking", "car", math.MaxInt64), entry("f", "checking", "car", 1)}
	if _, err := h.Saving(Owed{}); err == nil {
		t.Error("more than fits was added up")
	}
	h = owingCar(0)
	h.Goals[0].TargetAmount = money.New(math.MaxInt64, "EUR")
	h.Goals[0].MonthlyContribution = usd(1)
	if _, err := h.Saving(Owed{}); err == nil {
		t.Error("a monthly amount in another currency was taken")
	}
}
