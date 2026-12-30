// SPDX-License-Identifier: MIT

package goals

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// goalCurrency is the currency a goal is counted in. Goals of old versions may only have one on
// what they have.
func goalCurrency(goal domain.Goal) string {
	if goal.TargetAmount.Currency != "" {
		return goal.TargetAmount.Currency
	}
	return goal.CurrentAmount.Currency
}

// inPlace returns what a goal has in an account, or what it has that is not tied to one. The
// currency is empty when it has nothing there.
func inPlace(goal domain.Goal, accountID string) money.Money {
	if accountID == "" {
		if goal.CurrentAmount.Currency == "" && goal.CurrentAmount.IsZero() {
			return money.Zero(goalCurrency(goal))
		}
		return goal.CurrentAmount
	}
	for _, allocation := range goal.Allocations {
		if allocation.AccountID == accountID {
			return allocation.Amount
		}
	}
	return money.Money{}
}

// take lowers what a goal has in a place. It is refused with a code when the goal has less there.
func take(goal domain.Goal, accountID string, amount money.Money, code string) (domain.Goal, error) {
	left := inPlace(goal, accountID)
	if left.Currency == "" {
		left.Currency = amount.Currency
	}
	rest, err := left.Sub(amount)
	if err != nil {
		return goal, unusable(err)
	}
	if rest.IsNegative() {
		return goal, problem("amount", code, left)
	}
	if accountID == "" {
		goal.CurrentAmount = rest
		return goal, nil
	}
	place := slices.IndexFunc(goal.Allocations, func(a domain.GoalAllocation) bool { return a.AccountID == accountID })
	goal.Allocations = slices.Clone(goal.Allocations)
	if rest.IsZero() {
		goal.Allocations = slices.Delete(goal.Allocations, place, place+1)
	} else {
		goal.Allocations[place].Amount = rest
	}
	return goal, nil
}

// unclaimed returns what an account holds beyond what is set aside there for all goals, by the
// transactions up to and including today. It is negative when more is set aside than there is.
func unclaimed(r kernel.Reader, account domain.Account, today time.Time, rates currency.Rates) (money.Money, error) {
	transactions, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return money.Money{}, err
	}
	all, err := goalbook.All(r, today)
	if err != nil {
		return money.Money{}, err
	}
	balance, err := balanceOf(account, transactions, today)
	if err != nil {
		return money.Money{}, err
	}
	room, err := goalplan.NewRoom(account, balance, money.Zero(account.Currency), all, rates)
	if err != nil {
		return money.Money{}, unusable(err)
	}
	if len(room.Missing) > 0 {
		return money.Money{}, problem("amount", ProblemRate, room.Missing[0])
	}
	left, err := room.Unclaimed()
	if err != nil {
		return money.Money{}, unusable(err)
	}
	return left, nil
}

// balanceOf is what an account holds by the transactions up to and including a day.
func balanceOf(account domain.Account, transactions []domain.Transaction, day time.Time) (money.Money, error) {
	return ledger.BalanceThrough(account, transactions, day)
}

// fits refuses an amount that is more than an account can give.
func fits(account domain.Account, amount, most money.Money) error {
	if amount.Amount <= most.Amount {
		return nil
	}
	if most.IsNegative() {
		most = money.Zero(most.Currency)
	}
	return problem("amount", ProblemTooMuch, account.Name, most)
}

// reached reports whether a goal about money has its target. It has not when that is unknown.
func reached(goal domain.Goal, rates currency.Rates, today time.Time) bool {
	attained, err := goals.Attain(goal, goals.TaskSummary{}, rates, today)
	return err == nil && attained.Reached
}
