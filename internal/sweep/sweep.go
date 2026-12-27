// SPDX-License-Identifier: MIT

// Package sweep works out what an account holds beyond what it should keep, for the rules that
// suggest moving the rest to another account and for the monthly automatic transfers.
//
// Money that is set aside for goals stays where it is. All amounts are in the currency of the account
// that sends the money.
package sweep

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/savings"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// Fits reports whether a rule can move money from one account to the other: from holds cash, both are
// in use, and they have the same currency.
func Fits(from, to domain.Account) bool {
	return from.ID != to.ID && from.Currency == to.Currency && transfer.CanSend(from) && transfer.CanReceive(to)
}

// Due reports whether a rule may suggest a transfer on a day. After one was approved or dismissed it
// waits for as many calendar days as its cadence says. Every date counts as the day it shows where it
// was written.
func Due(rule domain.SweepRule, today time.Time) bool {
	if !rule.Enabled {
		return false
	}
	last, ok := parseDay(rule.LastProposed)
	return !ok || !dateutil.CalendarDayUTC(today).Before(last.AddDate(0, 0, rule.Cadence.CadenceDays()))
}

func parseDay(text string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, time.DateOnly} {
		if t, err := time.Parse(layout, text); err == nil {
			return dateutil.CalendarDayUTC(t), true
		}
	}
	return time.Time{}, false
}

// Reserved returns how much of an account is set aside for goals and other plans. A transfer that was
// decided and not made yet counts where the money still is (#690), as long as waiting.Open keeps it
// open on today (neither endpoint is archived and no transfer on or before today has settled it).
// An entry of an older version does not say where that is, and counts at the account it is for.
// It fails when a part of it cannot be converted, because sweeping would then take money that is
// spoken for.
func Reserved(account domain.Account, all []domain.Goal, earmarks []domain.Earmark, accounts []domain.Account, transactions []domain.Transaction, rates currency.Rates, today time.Time) (money.Money, error) {
	position := goals.BuildAccountReservations(all, []domain.Account{account}, nil, rates).ByAccount[account.ID]
	if !position.ReservedKnown {
		return money.Money{}, position.Err
	}
	if len(accounts) == 0 {
		accounts = []domain.Account{account}
	}
	open, err := waiting.Open(earmarks, accounts, transactions, rates, today)
	if err != nil {
		return money.Money{}, fmt.Errorf("money that leaves %q: %w", account.ID, err)
	}
	var aside []money.Money
	var leaving []domain.Earmark
	for _, earmark := range open {
		switch {
		case earmark.FromID == account.ID:
			leaving = append(leaving, earmark)
		case earmark.FromID == "" && earmark.DestinationID == account.ID:
			aside = append(aside, waiting.Amount(earmark))
		}
	}
	leaves, err := waiting.Leaving(leaving, func(string, string) money.Money { return money.Money{} })
	if err != nil {
		return money.Money{}, fmt.Errorf("money that leaves %q: %w", account.ID, err)
	}
	if amount, ok := leaves[account.ID]; ok {
		aside = append(aside, amount)
	}
	total := position.Reserved
	for _, amount := range aside {
		converted, err := rates.Convert(amount, account.Currency)
		if err != nil {
			return money.Money{}, fmt.Errorf("money set aside in %q: %w", account.ID, err)
		}
		if total, err = total.Add(converted); err != nil {
			return money.Money{}, fmt.Errorf("money set aside in %q: %w", account.ID, err)
		}
	}
	return total, nil
}

// Excess returns what can leave a balance while keep and the reserved money stay. It is never negative.
func Excess(balance, keep, reserved int64) (int64, error) {
	floor, err := money.Add(keep, max(0, reserved))
	if err != nil {
		return 0, err
	}
	if balance <= floor {
		return 0, nil
	}
	return money.Sub(balance, floor)
}

// RoundUps returns what rounding every expense of an account in [start, end) up to a multiple of step
// adds up to. Balance corrections are not expenses.
func RoundUps(transactions []domain.Transaction, accountID string, step int64, start, end time.Time) (int64, error) {
	var total int64
	for _, t := range transactions {
		if t.AccountID != accountID || !t.IsExpense() || t.IsBalanceCheckpoint() || !dateutil.InRange(t.Date, start, end) {
			continue
		}
		spent, err := money.Sub(0, t.Amount.Amount)
		if err != nil {
			return 0, err
		}
		if total, err = money.Add(total, savings.RoundUpDelta(spent, step)); err != nil {
			return 0, err
		}
	}
	return total, nil
}

// Unit returns what rounding up by the size 1 means for an account, in the smallest units that the
// household counts its currency in: one whole unit, or a hundred for a currency without decimals, where
// rounding to 1 would do nothing.
func Unit(code string, units currency.Units) int64 { return max(units.Whole(code), 100) }
