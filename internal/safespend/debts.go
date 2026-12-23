// SPDX-License-Identifier: MIT

package safespend

import (
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// Saving works out all goals about money, in the order the household gives to them. One that pays off a
// debt has what was paid off, see goalplan.WithDebts, and does not ask again for what owed and the
// earmarks pay to that debt this month. One payment does for all goals of the same debt. Accounts are all
// of the household here, whatever is in view.
func (h Household) Saving(owed Owed) ([]goalplan.Goal, error) {
	worked, err := goalplan.WithDebts(h.Goals, h.Accounts, h.Balances, h.Transactions, h.Rates, h.Today)
	if err != nil {
		return nil, fmt.Errorf("safespend: goals that pay off a debt: %w", err)
	}
	all, err := goalplan.All(worked, h.Rates, h.Today)
	if err != nil {
		return nil, fmt.Errorf("safespend: what goals ask for: %w", err)
	}
	paid := map[string]money.Money{}
	for i := range all {
		g := &all[i]
		debt, ok := goalplan.DebtOf(g.Goal, h.Accounts)
		if !ok || !g.Needs.IsPositive() {
			continue
		}
		so, seen := paid[debt.ID]
		if !seen {
			if so, err = h.paidAnyway(debt, owed); err != nil {
				return nil, err
			}
		}
		others, err := h.Rates.Convert(so, g.Needs.Currency)
		if err != nil {
			return nil, fmt.Errorf("safespend: payments to debt %s: %w", debt.ID, err)
		}
		g.Needs.Amount = goalplan.StillAsks(g.Needs.Amount, others.Amount)
		more, err := h.Rates.Convert(g.Needs, debt.Currency)
		if err == nil {
			paid[debt.ID], err = so.Add(more)
		}
		if err != nil {
			return nil, fmt.Errorf("safespend: payments to debt %s: %w", debt.ID, err)
		}
	}
	return all, nil
}

// paidAnyway adds up what goes to a debt until the end of the month without its goals: the bills for it,
// or the transfers that were decided on Allocate when they come to more, because those pay the bills too.
// What has no exchange rate is left out, so that a goal rather asks for too much than for too little.
func (h Household) paidAnyway(debt domain.Account, owed Owed) (money.Money, error) {
	due, decided := money.Zero(debt.Currency), money.Zero(debt.Currency)
	add := func(to *money.Money, amount money.Money) error {
		there, err := h.Rates.Convert(amount, debt.Currency)
		if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
			return nil
		}
		if err == nil {
			*to, err = to.Add(there)
		}
		if err != nil {
			return fmt.Errorf("safespend: payments to debt %s: %w", debt.ID, err)
		}
		return nil
	}
	for _, bill := range owed.All() {
		if pays(bill) == debt.ID {
			if err := add(&due, bill.Amount); err != nil {
				return due, err
			}
		}
	}
	for _, entry := range h.Earmarks {
		if entry.DestinationID != debt.ID || entry.FromID == "" {
			continue
		}
		amount := waiting.Amount(entry)
		if entry.Arrives != nil {
			amount = *entry.Arrives
		}
		if err := add(&decided, amount); err != nil {
			return due, err
		}
	}
	return money.New(max(due.Amount, decided.Amount), debt.Currency), nil
}
