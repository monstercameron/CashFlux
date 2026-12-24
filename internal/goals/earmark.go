// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ErrNoAccount means that a goal has no account in which money can be set aside for it.
var ErrNoAccount = errors.New("the goal has no account to keep money in")

// EarmarkAccount returns the account in which money for a goal is set aside: the first one linked.
func EarmarkAccount(goal domain.Goal, accounts []domain.Account) (domain.Account, error) {
	if linked := goal.LinkedAccountIDs(); len(linked) > 0 {
		for _, account := range accounts {
			if account.ID == linked[0] && account.Currency != "" {
				return account, nil
			}
		}
	}
	return domain.Account{}, ErrNoAccount
}

// EarmarkRoom returns how much of an account's balance is not set aside for any goal yet, in the
// account's currency. It is zero when more is set aside than there is.
func EarmarkRoom(account domain.Account, balance money.Money, all []domain.Goal, rates currency.Rates) (money.Money, error) {
	room := balance
	for _, goal := range all {
		for _, allocation := range goal.Allocations {
			if allocation.AccountID != account.ID {
				continue
			}
			amount := allocation.Amount
			if amount.Currency == "" {
				amount.Currency = account.Currency
			}
			amount, err := rates.Convert(amount, account.Currency)
			if err != nil {
				return money.Money{}, fmt.Errorf("money set aside for %q: %w", goal.ID, err)
			}
			if room, err = room.Sub(amount); err != nil {
				return money.Money{}, fmt.Errorf("money left in %q: %w", account.ID, err)
			}
		}
	}
	if room.IsNegative() {
		return money.Zero(account.Currency), nil
	}
	return room, nil
}

// MostWithin returns the largest amount in a currency that is worth no more than room.
func MostWithin(room money.Money, code string, rates currency.Rates) (money.Money, error) {
	most, err := rates.Convert(room, code)
	if err != nil || !room.IsPositive() {
		return money.Zero(code), err
	}
	low, high := int64(0), most.Amount
	for low < high {
		middle := high - (high-low)/2
		worth, err := rates.Convert(money.New(middle, code), room.Currency)
		if err != nil {
			return money.Zero(code), err
		}
		if worth.Amount <= room.Amount {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return money.New(low, code), nil
}

// Earmark sets more money in an account aside for a goal. The goal passed in is not changed.
func Earmark(goal domain.Goal, account domain.Account, amount money.Money, rates currency.Rates) (domain.Goal, error) {
	allocations := append([]domain.GoalAllocation(nil), goal.Allocations...)
	goal.Allocations = allocations
	for i, allocation := range allocations {
		if allocation.AccountID != account.ID {
			continue
		}
		if allocation.Amount.Currency == "" {
			allocation.Amount.Currency = account.Currency
		}
		more, err := rates.Convert(amount, allocation.Amount.Currency)
		if err != nil {
			return goal, err
		}
		allocations[i].Amount, err = allocation.Amount.Add(more)
		return goal, err
	}
	converted, err := rates.Convert(amount, account.Currency)
	if err != nil {
		return goal, err
	}
	goal.Allocations = append(allocations, domain.GoalAllocation{AccountID: account.ID, Amount: converted})
	return goal, nil
}
