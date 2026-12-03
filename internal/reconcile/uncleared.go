// SPDX-License-Identifier: MIT

package reconcile

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Uncleared returns the transactions of one account that are not cleared yet, in their given order.
// The reconcile list, the "Mark all cleared" action and its preview all read this one selection.
func Uncleared(accountID string, txns []domain.Transaction) []domain.Transaction {
	inPeriod, _ := UnclearedThrough(accountID, txns, time.Time{})
	return inPeriod
}

// UnclearedThrough partitions an account's uncleared transactions into those
// dated on or before through (inPeriod) and those strictly after through
// (afterPeriod), by UTC calendar day. A zero through places all in inPeriod (#60).
func UnclearedThrough(accountID string, txns []domain.Transaction, through time.Time) (inPeriod, afterPeriod []domain.Transaction) {
	hasCutoff := !through.IsZero()
	var cutoff time.Time
	if hasCutoff {
		cutoff = dateutil.CalendarDayUTC(through)
	}
	for _, t := range txns {
		if t.AccountID != accountID || t.Cleared {
			continue
		}
		if hasCutoff && dateutil.CalendarDayUTC(t.Date).After(cutoff) {
			afterPeriod = append(afterPeriod, t)
			continue
		}
		inPeriod = append(inPeriod, t)
	}
	return inPeriod, afterPeriod
}
