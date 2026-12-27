// SPDX-License-Identifier: MIT

package safespend

import (
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// Saving works out all goals about money, in the order the household gives to them. One that pays off a
// debt has what was paid off, see goalplan.WithDebts, and does not ask again for what owed and the
// earmarks pay to that debt this month, nor in later months for what bills pay to it then (#780). One
// payment does for all goals of the same debt. Accounts are all of the household here, whatever is in view.
func (h Household) Saving(owed Owed) ([]goalplan.Goal, error) {
	effective, err := goals.Effective(h.Goals, h.Transactions, h.Accounts, h.Rates, h.Today)
	if err != nil {
		return nil, fmt.Errorf("safespend: sinking fund spending: %w", err)
	}
	balances := h.Balances
	worked, err := goalplan.WithDebts(effective, h.Accounts, balances, h.Transactions, h.Rates, h.Today)
	if err != nil {
		return nil, fmt.Errorf("safespend: goals that pay off a debt: %w", err)
	}
	all, err := goalplan.All(worked, h.Rates, h.Today)
	if err != nil {
		return nil, fmt.Errorf("safespend: what goals ask for: %w", err)
	}
	paid, monthly := map[string]money.Money{}, map[string]money.Money{} // by goals before this one
	for i := range all {
		g := &all[i]
		debt, ok := goalplan.DebtOf(g.Goal, h.Accounts)
		if !ok {
			continue
		}
		if goalplan.DebtArchived(g.Goal, h.Accounts) {
			g.Needs = money.Zero(g.TargetAmount.Currency)
			g.Part, g.ByDay, g.Flat, g.Later = nil, nil, nil, nil
			g.Missing = nil
			continue
		}
		if !g.Known() || g.Reached() {
			continue
		}
		if balances == nil {
			if balances, err = ledger.BalancesThrough(h.Accounts, h.Transactions, h.Today); err != nil {
				return nil, fmt.Errorf("safespend: balances for debt %s: %w", debt.ID, err)
			}
		}
		if _, seen := paid[debt.ID]; !seen {
			paid[debt.ID], monthly[debt.ID] = money.Zero(debt.Currency), money.Zero(debt.Currency)
		}
		due, err := h.paidAnyway(debt, owed)
		if err != nil {
			return nil, err
		}
		debtOwed, err := goalplan.Owed(debt, balances[debt.ID])
		if err != nil {
			return nil, fmt.Errorf("safespend: owed on debt %s: %w", debt.ID, err)
		}
		debtInGoal, err := h.Rates.Convert(debtOwed, g.TargetAmount.Currency)
		if err != nil {
			return nil, fmt.Errorf("safespend: balance of debt %s: %w", debt.ID, err)
		}
		g.DebtID = debt.ID
		g.DebtBalance = money.New(max(debtInGoal.Amount, 0), g.TargetAmount.Currency)
		if now, later, known := goalplan.DebtRates(debt, h.Today); known && (now.APR > 0 || len(later) > 0) {
			g.DebtAPR, g.DebtLater = now.APR, later
			if err := applyDebtMonthly(g, debt, h.Today); err != nil {
				return nil, fmt.Errorf("safespend: monthly payment for debt %s: %w", debt.ID, err)
			}
		}
		if g.Paused {
			until := dateutil.CalendarDayUTC(g.PausedUntil)
			g.Wait = (until.Year()-h.Today.Year())*12 + int(until.Month()-h.Today.Month())
		}
		for _, part := range []struct {
			to   *money.Money
			from money.Money
		}{{&g.Due, due}, {&g.OthersDue, paid[debt.ID]}, {&g.Bills, money.New(owed.Each[debt.ID].Amount, debt.Currency)}, {&g.Others, monthly[debt.ID]}} {
			if *part.to, err = h.Rates.Convert(part.from, g.Needs.Currency); err != nil {
				return nil, fmt.Errorf("safespend: payments to debt %s: %w", debt.ID, err)
			}
		}
		g.Needs.Amount = goalplan.StillAsks(goalplan.StillAsks(g.Needs.Amount, g.Due.Amount), g.OthersDue.Amount)
		if err := h.also(paid, debt, g.Needs); err != nil {
			return nil, err
		}
		if next := g.Next(); next != nil && g.Active() {
			if err := h.also(monthly, debt, *next); err != nil {
				return nil, err
			}
		}
	}
	return all, nil
}

// also adds what a goal pays to what goes to its debt.
func (h Household) also(goes map[string]money.Money, debt domain.Account, amount money.Money) error {
	more, err := h.Rates.Convert(amount, debt.Currency)
	if err == nil {
		goes[debt.ID], err = goes[debt.ID].Add(more)
	}
	if err != nil {
		return fmt.Errorf("safespend: payments to debt %s: %w", debt.ID, err)
	}
	return nil
}

// billsFor adds up the bills in owed that pay place, converted into code via h.Rates.
// Bills without an exchange rate to code are skipped so nothing invents a rate.
func (h Household) billsFor(place, code string, owed Owed) (money.Money, error) {
	total := money.Zero(code)
	if code == "" {
		return total, nil
	}
	for _, bill := range owed.All() {
		if pays(bill) != place {
			continue
		}
		there, err := h.Rates.Convert(bill.Amount, code)
		if noRate(err) {
			continue
		}
		if err == nil {
			total, err = total.Add(there)
		}
		if err != nil {
			return total, fmt.Errorf("safespend: payments to debt %s: %w", place, err)
		}
	}
	return total, nil
}

// paidAnyway adds up what goes to a debt until the end of the month without its goals: the bills for it,
// or the transfers that were decided on Allocate when they come to more, because those pay the bills too.
// What has no exchange rate is left out, so that a goal rather asks for too much than for too little.
func (h Household) paidAnyway(debt domain.Account, owed Owed) (money.Money, error) {
	due, err := h.billsFor(debt.ID, debt.Currency, owed)
	if err != nil {
		return due, err
	}
	decided := money.Zero(debt.Currency)
	open, err := h.openEarmarks()
	if err != nil {
		return due, fmt.Errorf("safespend: payments to debt %s: %w", debt.ID, err)
	}
	for _, entry := range open {
		if entry.DestinationID != debt.ID || entry.FromID == "" {
			continue
		}
		amount := waiting.Amount(entry)
		if entry.Arrives != nil {
			amount = *entry.Arrives
		}
		there, err := h.Rates.Convert(amount, debt.Currency)
		if noRate(err) {
			continue
		}
		if err == nil {
			decided, err = decided.Add(there)
		}
		if err != nil {
			return due, fmt.Errorf("safespend: payments to debt %s: %w", debt.ID, err)
		}
	}
	return money.New(max(due.Amount, decided.Amount), debt.Currency), nil
}

func noRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

// applyDebtMonthly recomputes a target-dated debt payoff goal's monthly requirement using the
// exact debt-step binary search (goalplan.LeastDebt) over the full remaining debt balance so that
// what the goal asks for and the finish month in goalplan.Paths agree to the minor unit.
func applyDebtMonthly(g *goalplan.Goal, debt domain.Account, today time.Time) error {
	if g.TargetDate.IsZero() {
		return nil
	}
	from := dateutil.CalendarDayUTC(today)
	if g.Paused {
		from = dateutil.CalendarDayUTC(g.PausedUntil)
	}
	start, err := g.Have.Sub(g.Aside)
	if err == nil {
		start, err = start.Add(g.Used)
	}
	if err != nil {
		return err
	}
	missing := max(g.TargetAmount.Amount-start.Amount, 0)
	debtStart := g.DebtBalance.Amount
	if g.Paused {
		missing = g.ToGo.Amount
	} else {
		debtStart, err = money.Add(debtStart, g.Aside.Amount)
		if err != nil {
			return err
		}
		debtStart = max(debtStart, 0)
	}
	if missing <= 0 {
		return nil
	}
	apr, later := g.DebtAPR, g.DebtLater
	if g.Paused {
		// The months are counted from the one in which the pause ends.
		now, after, _ := goalplan.DebtRates(debt, from)
		apr, later = now.APR, after
	}
	rate, err := goalplan.DebtMonthlyRate(apr)
	if err != nil {
		return err
	}
	months := goalplan.MonthsLeft(from, g.TargetDate)
	level, err := goalplan.LeastDebt(debtStart, missing, months, rate, later...)
	if err != nil {
		return err
	}
	byDay := money.New(level, g.TargetAmount.Currency)
	g.ByDay = &byDay
	if !g.Goal.MonthlyContribution.IsPositive() {
		g.Part = &byDay
		if g.Active() {
			needs := max(byDay.Amount-g.Aside.Amount, 0)
			g.Needs = money.New(min(needs, g.ToGo.Amount), g.TargetAmount.Currency)
		}
	}
	return nil
}
