// SPDX-License-Identifier: MIT

package notificationview

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// NoSpendStreak returns the first of the completed days without a counting expense that end yesterday, and
// how many there are, at most maximum. They are bounded by the first transaction on or before today: days before a
// household started recording say nothing. Today, future entries, transfers, balance
// corrections, report-excluded entries and fully refunded purchases do not interrupt the
// streak. Dates retain the transaction's own calendar day, matching the ledger's date labels.
func NoSpendStreak(txns []domain.Transaction, now time.Time, maximum int) (since time.Time, days int) {
	today, first := dateutil.CalendarDayUTC(now), time.Time{}
	for i := range txns {
		txn := &txns[i]
		day := dateutil.CalendarDayUTC(txn.Date)
		if day.After(today) {
			continue
		}
		if first.IsZero() || day.Before(first) {
			first = day
		}
		if day.Before(today) && !day.Before(since) && txn.CountsInReports() && !txn.IsBalanceCheckpoint() && txn.IsExpense() {
			since = day.AddDate(0, 0, 1)
		}
	}
	if first.IsZero() {
		return since, 0
	}
	if since.IsZero() {
		since = first
	}
	return since, max(0, min(maximum, dateutil.DaysBetween(since, today)))
}
