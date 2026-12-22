// SPDX-License-Identifier: MIT

// Package valuation derives summary figures from an account's recorded balance
// snapshots (the manual valuation history of an illiquid asset like a home, car,
// or investment). Pure Go, no syscall/js — unit-tested natively.
package valuation

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// MonthToDateChange returns how much an account's value has moved since the start of the current
// calendar month: current minus the value as of month start.
//
// A snapshot holds the opening value that was set on its day, and the balance is that value plus
// every transaction on the account. The value at month start is therefore the opening value from the
// most recent snapshot dated at or before the first of the month, plus the transactions dated before
// it. If the account has no snapshot that old (its history began this month), its value at the start
// is the earliest snapshot, so a freshly tracked asset still reports its change so far. Of several
// snapshots on the day that counts, the last one listed wins: it corrected the others.
//
// transactions are those of the account. ok is false when there are no snapshots to compare against,
// or when the amounts are too large or in another currency than current. Snapshots need not be
// pre-sorted.
func MonthToDateChange(snaps []domain.BalanceSnapshot, transactions []domain.Transaction, current money.Money, now time.Time) (change money.Money, ok bool) {
	if len(snaps) == 0 {
		return money.Money{}, false
	}
	monthStart := dateutil.MonthStart(now)
	earliest := snaps[0]
	var opening *domain.BalanceSnapshot // at or before month start
	for i, s := range snaps {
		if s.AsOf.Before(earliest.AsOf) {
			earliest = s
		}
		if !s.AsOf.After(monthStart) && (opening == nil || !s.AsOf.Before(opening.AsOf)) {
			opening = &snaps[i]
		}
	}
	if opening == nil {
		opening = &earliest
	}
	start := money.New(opening.BalanceMinor, current.Currency)
	if opening.Currency != "" && opening.Currency != current.Currency {
		return money.Money{}, false
	}
	for _, t := range transactions {
		if !t.Date.Before(monthStart) {
			continue
		}
		var err error
		if start, err = start.Add(t.Amount); err != nil {
			return money.Money{}, false
		}
	}
	change, err := current.Sub(start)
	return change, err == nil
}
