// SPDX-License-Identifier: MIT

package goalplan

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// Holds reports whether an account can hold money for goals: it is in use and is a checking, debit,
// savings or cash account.
func Holds(account domain.Account) bool { return transfer.CanSend(account) }

// Room is what an account has for goals, in its currency.
type Room struct {
	// Balance is what is in it, and Aside what is set aside there for the goals of everybody,
	// finished ones that still hold money included.
	Balance, Aside money.Money
	// Going is what still has to leave it, and not below zero.
	Going money.Money
	// Missing are the currencies of set aside amounts that have no rate, sorted. Nothing can be
	// given then, because nobody knows what is left.
	Missing []string
}

// NewRoom works out the room of an account from its balance and what still has to leave it.
func NewRoom(account domain.Account, balance, going money.Money, goals []domain.Goal, rates currency.Rates) (Room, error) {
	var amounts []money.Money
	for _, goal := range goals {
		for _, a := range goal.Allocations {
			if a.AccountID != account.ID {
				continue
			}
			if a.Amount.Currency == "" {
				a.Amount.Currency = account.Currency
			}
			amounts = append(amounts, a.Amount)
		}
	}
	room := Room{Balance: balance, Going: going}
	var err error
	if room.Aside, room.Missing, err = Sum(amounts, account.Currency, rates); err != nil {
		return Room{}, fmt.Errorf("money set aside in account %q: %w", account.ID, err)
	}
	return room, nil
}

// Unclaimed is what the account holds beyond what is set aside there. It is below zero when more is
// set aside than there is.
func (r Room) Unclaimed() (money.Money, error) { return r.Balance.Sub(r.Aside) }

// Over is how much more is set aside than the account holds, and never below zero. A balance below zero
// counts as nothing: money that is owed is not set aside too much.
func (r Room) Over() money.Money {
	return money.New(max(0, r.Aside.Amount-max(0, r.Balance.Amount)), r.Aside.Currency)
}

// Free is what the account can give goals now, after what still has to leave it. It is never below
// zero.
func (r Room) Free() (money.Money, error) {
	if len(r.Missing) > 0 {
		return money.Zero(r.Balance.Currency), nil
	}
	left, err := r.Unclaimed()
	if err != nil {
		return money.Money{}, err
	}
	return lacking(left, r.Going)
}
