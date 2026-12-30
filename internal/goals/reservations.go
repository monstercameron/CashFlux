// SPDX-License-Identifier: MIT

package goals

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ErrReservationUnavailable identifies a missing account or balance.
var ErrReservationUnavailable = errors.New("goal reservation source is unavailable")

// ErrInvalidReservation identifies a negative stored reservation.
var ErrInvalidReservation = errors.New("goal reservation amount is negative")

// ReservationGoal identifies one goal claiming an account. Duplicate allocation
// rows, and even repeated records with the same goal ID, remain one identity.
type ReservationGoal struct{ ID, Name string }

// AccountReservation is one account's reservation position in its native
// currency. Amounts are usable only with their Known flag. Free is signed;
// Over is nonnegative. Overbooked can also establish a breach when positive
// native reservations overflow, even though its exact amount is unavailable.
type AccountReservation struct {
	Account                            domain.Account
	Exists                             bool
	Balance, Reserved, Free, Over      money.Money
	BalanceKnown, ReservedKnown, Known bool
	Overbooked                         bool
	GoalRefs                           []ReservationGoal
	Err                                error
}

// ReservationIndex is an immutable household reservation snapshot. ByCurrency
// retains checked source-currency sums for funding's rounding-aware increments.
// Incomplete/ExcludedCurrencies describe reservation errors, including references
// to missing accounts; unavailable unreserved balances are per-account only.
type ReservationIndex struct {
	ByAccount          map[string]AccountReservation
	ByCurrency         map[string]map[string]int64
	Incomplete         bool
	ExcludedCurrencies []string
}

// Warnings returns known breaches and unavailable claimed positions, ordered by
// account name then ID. minimumGoals counts unique goal identities, not rows.
func (index ReservationIndex) Warnings(minimumGoals int) []AccountReservation {
	var warnings []AccountReservation
	for _, p := range index.ByAccount {
		if len(p.GoalRefs) >= max(1, minimumGoals) && (!p.Known || p.Overbooked) {
			warnings = append(warnings, p)
		}
	}
	slices.SortFunc(warnings, func(a, b AccountReservation) int {
		return cmp.Or(strings.Compare(a.Account.Name, b.Account.Name), strings.Compare(a.Account.ID, b.Account.ID))
	})
	return warnings
}

// BuildAccountReservations aggregates all retained reservations, including
// archived goals and archived sources. Source currencies are summed before FX,
// preventing individually rounded small amounts from disappearing. Missing FX,
// invalid balances and arithmetic errors never become an available zero balance.
func BuildAccountReservations(all []domain.Goal, accounts []domain.Account, balances map[string]money.Money, rates currency.Rates) ReservationIndex {
	claims := make(map[string]*claim, len(accounts))
	for _, a := range accounts {
		none := money.Zero(a.Currency)
		claims[a.ID] = &claim{AccountReservation: AccountReservation{Account: a, Exists: true, Reserved: none, Free: none, Over: none}}
	}
	for _, g := range all {
		for _, allocation := range g.Allocations {
			if allocation.Amount.Amount == 0 {
				continue
			}
			c := claims[allocation.AccountID]
			if c == nil {
				c = &claim{AccountReservation: AccountReservation{Account: domain.Account{ID: allocation.AccountID}}}
				claims[allocation.AccountID] = c
			}
			c.add(g, allocation.Amount)
		}
	}
	index := ReservationIndex{ByAccount: make(map[string]AccountReservation, len(claims)), ByCurrency: map[string]map[string]int64{}}
	excluded := map[string]bool{}
	for id, c := range claims {
		c.convert(rates)
		balance, present := balances[id]
		c.compare(balance, present)
		index.ByAccount[id] = c.AccountReservation
		if c.sums != nil {
			index.ByCurrency[id] = c.sums
		}
		index.Incomplete = index.Incomplete || c.broken || !c.Known && len(c.GoalRefs) > 0
		for _, code := range c.excluded {
			excluded[code] = true
		}
	}
	delete(excluded, "")
	index.ExcludedCurrencies = slices.Sorted(maps.Keys(excluded))
	return index
}

// claim is what goals reserve in one account while it is being added up.
type claim struct {
	AccountReservation
	sums     map[string]int64 // by currency
	broken   bool             // Reserved is not all of it
	overflow bool             // more is reserved than a number holds
	excluded []string         // currencies that are not counted
}

func (c *claim) fail(code string, err error) {
	c.broken = true
	c.excluded = append(c.excluded, code)
	c.explain("reservations", err)
}

// explain keeps the first error of the account.
func (c *claim) explain(what string, err error) {
	if c.Err == nil {
		c.Err = fmt.Errorf("goals: account %q %s: %w", c.Account.ID, what, err)
	}
}

func (c *claim) add(g domain.Goal, amount money.Money) {
	if !slices.ContainsFunc(c.GoalRefs, func(r ReservationGoal) bool { return r.ID == g.ID }) {
		c.GoalRefs = append(c.GoalRefs, ReservationGoal{g.ID, g.Name})
	}
	switch {
	case !c.Exists:
		c.fail(amount.Currency, ErrReservationUnavailable)
		return
	case amount.Amount < 0:
		c.fail(amount.Currency, ErrInvalidReservation)
		return
	case c.sums == nil:
		c.sums = map[string]int64{}
	}
	total, err := money.Add(c.sums[amount.Currency], amount.Amount)
	if err != nil {
		c.overflow = c.overflow || amount.Currency == c.Account.Currency
		c.fail(c.Account.Currency, err)
		return
	}
	c.sums[amount.Currency] = total
}

// convert adds the sums up in the currency of the account.
func (c *claim) convert(rates currency.Rates) {
	for _, code := range slices.Sorted(maps.Keys(c.sums)) {
		converted, err := rates.Convert(money.New(c.sums[code], code), c.Account.Currency)
		if err != nil {
			c.fail(code, err)
			continue
		}
		total, err := c.Reserved.Add(converted)
		if err != nil {
			c.overflow = true
			c.fail(code, err)
			continue
		}
		c.Reserved = total
	}
}

// compare says what the balance of the account leaves free.
func (c *claim) compare(balance money.Money, present bool) {
	c.ReservedKnown = c.Exists && !c.broken
	if !c.ReservedKnown {
		c.Reserved = money.Zero(c.Account.Currency)
	}
	c.BalanceKnown = c.Exists && present && balance.Currency == c.Account.Currency
	if c.BalanceKnown {
		c.Balance = balance
	} else {
		c.explain("balance", ErrReservationUnavailable)
	}
	bothKnown := c.ReservedKnown && c.BalanceKnown
	c.Overbooked = c.overflow || bothKnown && c.Reserved.Amount > max(0, c.Balance.Amount)
	if bothKnown {
		free, err := c.Balance.Sub(c.Reserved)
		if err == nil {
			c.Free = free
			if c.Overbooked {
				c.Over, err = c.Reserved.Sub(c.Balance)
			}
		}
		if err != nil {
			c.explain("headroom", err)
		}
		c.Known = c.Err == nil
	}
	if !c.Known && len(c.GoalRefs) > 0 && (!c.BalanceKnown || c.ReservedKnown) {
		c.excluded = append(c.excluded, c.Account.Currency)
	}
}
