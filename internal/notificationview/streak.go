// SPDX-License-Identifier: MIT

package notificationview

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// NoSpendStreak counts completed days without a counting expense, ending yesterday and
// bounded by maximum and by the first transaction on or before today: days before a
// household started recording say nothing. Today, future entries, transfers, balance
// corrections, report-excluded entries and fully refunded purchases do not interrupt the
// streak. Dates retain the transaction's own calendar day, matching the ledger's date labels.
func NoSpendStreak(txns []domain.Transaction, now time.Time, maximum int) int {
	today := dateutil.CalendarDayUTC(now)
	spendDays := make(map[string]bool)
	var first time.Time
	for i := range txns {
		txn := &txns[i]
		day := dateutil.CalendarDayUTC(txn.Date)
		if day.After(today) {
			continue
		}
		if first.IsZero() || day.Before(first) {
			first = day
		}
		if txn.CountsInReports() && !txn.IsBalanceCheckpoint() && txn.IsExpense() {
			spendDays[day.Format("2006-01-02")] = true
		}
	}
	if first.IsZero() {
		return 0
	}
	maximum = min(maximum, dateutil.DaysBetween(first, today))
	for i := 1; i <= maximum; i++ {
		if spendDays[today.AddDate(0, 0, -i).Format("2006-01-02")] {
			return i - 1
		}
	}
	if maximum < 0 {
		return 0
	}
	return maximum
}
