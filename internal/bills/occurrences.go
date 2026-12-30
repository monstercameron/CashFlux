// SPDX-License-Identifier: MIT

package bills

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// OccurrencesWithin returns every bill occurrence due in [now, until] — unlike
// Upcoming/UpcomingAll, which yield one NEXT occurrence per bill, this projects
// each bill's repeat schedule through the whole window. Callers that plan or
// render across months (the smart pay schedule, the bills calendar) need next
// month's occurrence of a monthly bill to exist as its own item: paying a bill
// ahead means paying NEXT month's occurrence on one of THIS month's paydays,
// which is impossible if the occurrence isn't in the data. Liability statements
// repeat monthly on their due-day (month-end clamped); recurring outflows step
// by their cadence. Occurrence identity is (account, date, name), so two
// occurrences of one bill are distinct items. Iteration is bounded so a
// degenerate imported schedule cannot loop forever.
//
// Duplicates are removed (DedupeObligations): the statement of a debt and the monthly item that pays it are
// one payment, and no caller has to think of it.
func OccurrencesWithin(accounts []domain.Account, recurring []domain.Recurring, now, until time.Time, rates currency.Rates) []Bill {
	return Within(DedupeObligations(occurrencesRaw(accounts, recurring, now, until, rates), recurring), now, until)
}

// Within returns the bills that are due from from to until, both included. A payment that somebody
// moved out of that time has to be there while duplicates are looked for, and goes afterwards.
func Within(list []Bill, from, until time.Time) []Bill {
	from, until = dateutil.CalendarDayUTC(from), dateutil.CalendarDayUTC(until)
	return slices.DeleteFunc(list, func(b Bill) bool { return b.DueDate.Before(from) || b.DueDate.After(until) })
}

// occurrencesRaw projects the schedules without collapsing the dual bill
// identity. Only OccurrencesWithin calls it — the raw list is an intermediate,
// never an answer.
func occurrencesRaw(accounts []domain.Account, recurring []domain.Recurring, now, until time.Time, rates currency.Rates) []Bill {
	end := dateutil.CalendarDayUTC(until)
	var out []Bill
	for _, a := range accounts {
		if !billed(a) {
			continue
		}
		first := NextDue(a.DueDayOfMonth, now)
		if !a.OriginationDate.IsZero() {
			if orig := dateutil.CalendarDayUTC(a.OriginationDate); first.Before(orig) {
				first = NextDue(a.DueDayOfMonth, orig)
			}
		}
		for due, i := first, 0; !due.After(end) && i < 120; i++ {
			out = append(out, ofDebt(a, due, now))
			due = NextDue(a.DueDayOfMonth, due.AddDate(0, 0, 1))
		}
	}
	start := dateutil.CalendarDayUTC(now)
	for _, r := range recurring {
		if r.Paused || !r.Amount.IsNegative() || r.ID == "" || r.Label == "" || txnclassify.PaysArchived(r, accounts) {
			continue
		}
		r = byDay(r)
		for _, p := range r.OpenPayments(start, end) {
			out = append(out, ofItem(r, p, now))
		}
		for _, p := range r.MovedOut(start, end) {
			out = append(out, ofItem(r, p, now))
		}
	}
	return PayersOf(accounts, recurring, rates).Merge(Sorted(out))
}
