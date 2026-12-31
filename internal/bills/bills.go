// SPDX-License-Identifier: MIT

// Package bills derives upcoming bills from the user's accounts and recurring
// cash flows (B22). It is a pure, derived read: each liability account that has a
// statement due-day and a minimum payment becomes a recurring monthly bill, and
// each negative recurring cash flow becomes a bill-like upcoming payment. It
// owns no store — paid/unpaid status builds on top of this.
//
// Pure Go, no syscall/js; due-date math reuses the standard library calendar so
// month-end clamping (a "due on the 31st" bill in February) is handled correctly.
package bills

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Bill is one upcoming payment derived from an account.
type Bill struct {
	AccountID string
	Name      string
	Amount    money.Money // the minimum payment due (positive)
	DueDate   time.Time   // the next due date on or after the reference time
	// Scheduled is the day the rhythm of an item puts the payment on, when somebody moved it to
	// DueDate. It is zero for all others; Named has the day under which the payment is known.
	Scheduled time.Time
	DaysUntil int  // whole days from the reference date to DueDate (0 = due today)
	Autopay   bool // C154/C157: biller charges this automatically (recurring-derived bills only)
	// TransferAccountID is the unambiguous liability destination of a recurring
	// payment. Empty means the scheduled item remains ordinary spending.
	TransferAccountID   string
	TransferAccountName string
	// Missed counts the due dates between DueDate and today that nobody has dealt with either. Only
	// Outstanding sets it.
	Missed int
	// Waiting is set for the payment of a debt whose day has passed and that is not late: it can still be
	// booked, or a part of it came in. Only Behind sets it.
	Waiting bool
	// Part means that a part of it came in, and Amount is the rest.
	Part bool
	// AnchorAccountID is set by DedupeObligations when this bill absorbed the
	// liability-statement bill for the SAME real payment: it names the liability
	// account the payment settles, so a surface can still offer the account
	// (anchor chip, payoff drill-down) on the single merged row. Empty when the
	// bill was not a merge.
	AnchorAccountID string
}

// recurringAccountPrefix marks a Bill derived from a recurring flow rather than
// from a liability account's statement: its AccountID is "recurring:<id>".
const recurringAccountPrefix = "recurring:"

// Named returns the day that names the payment: what is paid, matched or skipped is stored under it,
// also when the payment was moved to another day.
func (b Bill) Named() time.Time {
	if b.Scheduled.IsZero() {
		return b.DueDate
	}
	return b.Scheduled
}

// absMoney returns the magnitude of m, clamping math.MinInt64 so damaged records never panic.
func absMoney(m money.Money) money.Money {
	out, err := m.AbsChecked()
	if err != nil {
		return money.New(math.MaxInt64, m.Currency)
	}
	return out
}

// ofItem is one payment of a recurring item as a bill.
func ofItem(r domain.Recurring, p domain.Payment, now time.Time) Bill {
	b := Bill{AccountID: RecurringBill(r.ID), Name: r.Label, Amount: absMoney(r.AmountOn(p.Scheduled)), DueDate: dateutil.CalendarDayUTC(p.Day),
		DaysUntil: dateutil.DaysBetween(now, p.Day), Autopay: r.Autopay}
	if !p.Day.Equal(p.Scheduled) {
		b.Scheduled = dateutil.CalendarDayUTC(p.Scheduled)
	}
	return b
}

// RecurringIDFromAccount extracts the recurring-flow id from a bill's AccountID
// when the bill was derived from a recurring rule, reporting ok=false for a
// liability-statement bill (which carries a real account id).
func RecurringIDFromAccount(accountID string) (string, bool) {
	return strings.CutPrefix(accountID, recurringAccountPrefix)
}

// OfDebt reports whether a bill is what a debt asks for and no recurring item: its id is that of the debt, and a
// transfer to it pays it.
func OfDebt(billID string) bool {
	_, repeats := RecurringIDFromAccount(billID)
	return !repeats
}

// RecurringBill is what a recurring item is called among bills.
func RecurringBill(recurringID string) string { return recurringAccountPrefix + recurringID }

// ofDebt is the payment that a debt asks for on a day as a bill.
func ofDebt(debt domain.Account, due, now time.Time) Bill {
	return Bill{AccountID: debt.ID, Name: debt.Name, Amount: absMoney(debt.PaymentOn(due)), DueDate: due, DaysUntil: dateutil.DaysBetween(now, due)}
}

// billed reports whether an account is a debt in use that has a payment of its own to list.
func billed(account domain.Account) bool {
	return !account.Archived && account.Class == domain.ClassLiability && account.Type != domain.TypeUtilities && asks(account)
}

// obligationKey is what an account bill and a recurring item share when they are the same bill.
type obligationKey struct {
	currency string
	amount   int64
	year     int
	month    time.Month
	day      int
}

func makeObligationKey(b Bill) obligationKey {
	y, m, d := b.Named().Date()
	return obligationKey{currency: b.Amount.Currency, amount: b.Amount.Amount, year: y, month: m, day: d}
}

// DedupeObligations collapses the DUAL BILL IDENTITY: a liability account's own
// statement bill and the recurring flow the household created to pay it are the
// SAME real payment, and listing both double-counts the money owed (a car loan
// showing as "Car payment (Marcus)" AND "Marcus's Car Loan" on the same day for
// the same amount).
//
// Two bills are the same obligation when they fall on the same date for the same
// amount and currency, and the recurring side repeats MONTHLY — only a monthly
// flow can mirror a monthly statement, so a weekly or quarterly flow that happens
// to coincide once is a coincidence, not a duplicate. This mirrors the
// (currency, amount, due-day) rule UpcomingAll already applies to the
// next-bill-per-account view; DedupeObligations is its equivalent for the
// multi-occurrence window OccurrencesWithin returns.
//
// The surviving row is the RECURRING one — it carries the household's own label,
// its posting mode, and the schedule that "mark paid" advances — and it records
// the liability account in AnchorAccountID so the merged row keeps both
// identities' capabilities. Input order is preserved.
//
// It is the last resort for a bill of which nobody knows which debt it pays. Payers.Merge comes first, and a
// bill that it found a debt for only stands for that one here.
func DedupeObligations(bs []Bill, recurring []domain.Recurring) []Bill {
	if len(bs) < 2 || len(recurring) == 0 {
		return slices.Clone(bs)
	}
	cadence := make(map[string]domain.RecurringCadence, len(recurring))
	for _, r := range recurring {
		if !r.PaysNoDebt {
			cadence[r.ID] = r.Cadence
		}
	}
	// Index the account-derived (statement) bills by obligation.
	var statement map[obligationKey][]int
	for i, b := range bs {
		if _, isRecurring := RecurringIDFromAccount(b.AccountID); isRecurring {
			continue
		}
		if statement == nil {
			statement = make(map[obligationKey][]int, len(bs))
		}
		k := makeObligationKey(b)
		statement[k] = append(statement[k], i)
	}
	if len(statement) == 0 {
		return slices.Clone(bs)
	}
	dropped := make([]bool, len(bs))
	var anchorOf []string
	// Bills that say which debt they pay come first, so that no other one takes its place.
	for _, says := range []bool{true, false} {
		for i, b := range bs {
			rid, isRecurring := RecurringIDFromAccount(b.AccountID)
			if !isRecurring || cadence[rid] != domain.CadenceMonthly || says != (b.TransferAccountID != "") {
				continue
			}
			for _, j := range statement[makeObligationKey(b)] {
				if dropped[j] || says && b.TransferAccountID != bs[j].AccountID {
					continue // already absorbed by an earlier occurrence, or the bill pays another debt
				}
				dropped[j] = true
				if anchorOf == nil {
					anchorOf = make([]string, len(bs))
				}
				anchorOf[i] = bs[j].AccountID
				break
			}
		}
	}
	out := make([]Bill, 0, len(bs))
	for i, b := range bs {
		if dropped[i] {
			continue
		}
		if anchorOf != nil && anchorOf[i] != "" {
			b.AnchorAccountID = anchorOf[i]
		}
		out = append(out, b)
	}
	return out
}

// Upcoming returns the next bill for each active liability account that has a
// due-day and a non-zero minimum payment, soonest first (ties broken by account
// id for determinism). Archived accounts and assets are skipped. now is the
// reference time; only its calendar date is used.
func Upcoming(accounts []domain.Account, now time.Time) []Bill {
	var out []Bill
	for _, a := range accounts {
		if billed(a) {
			out = append(out, ofDebt(a, NextDue(a.DueDayOfMonth, now), now))
		}
	}
	return Sorted(out)
}

// UpcomingAll returns account-derived bills plus negative recurring cash flows
// from Planning. Positive recurring items are income and are skipped. A recurring
// item whose NextDue is in the past is advanced by cadence until it lands on or
// after now, bounded to avoid bad imported schedules looping forever.
func UpcomingAll(accounts []domain.Account, recurring []domain.Recurring, now time.Time, rates currency.Rates) []Bill {
	out := Upcoming(accounts, now)
	for _, r := range recurring {
		if r.Paused || !r.Amount.IsNegative() || txnclassify.PaysArchived(r, accounts) {
			continue
		}
		if r.ID == "" || r.Label == "" {
			continue
		}
		next, ok := byDay(r).NextPayment(dateutil.CalendarDayUTC(now))
		if !ok {
			continue
		}
		out = append(out, ofItem(r, next, now))
	}
	out = PayersOf(accounts, recurring, rates).Merge(out)
	return Sorted(DedupeObligations(out, recurring))
}

// Identities returns every id this bill's occurrence may have been recorded
// under: its own, plus the liability it absorbed when it is a merged obligation.
//
// Paid marks are keyed by (bill id, due date). When the merge rule changed which
// of the two identities survives, marks recorded under the old one would have
// silently vanished — a bill the household had ticked off reappearing as unpaid.
// Readers check every identity; writers clear every identity.
func (b Bill) Identities() []string {
	if b.AnchorAccountID == "" || b.AnchorAccountID == b.AccountID {
		return []string{b.AccountID}
	}
	return []string{b.AccountID, b.AnchorAccountID}
}

// Sorted returns several lists of bills as one, soonest first.
func Sorted(lists ...[]Bill) []Bill {
	out := slices.Concat(lists...)
	slices.SortStableFunc(out, func(a, b Bill) int {
		return cmp.Or(a.DueDate.Compare(b.DueDate), cmp.Compare(a.AccountID, b.AccountID))
	})
	return out
}

// byDay returns an item with its next due date as a plain day.
func byDay(r domain.Recurring) domain.Recurring {
	if !r.NextDue.IsZero() {
		r.NextDue = dateutil.CalendarDayUTC(r.NextDue)
	}
	return r
}

// NextDue returns the next occurrence of the given day-of-month on or after the
// calendar date of from, clamped to the month's length so a due-day past the end
// of a short month (e.g. 31 in February) lands on the last day instead of
// overflowing into the next month.
func NextDue(dueDay int, from time.Time) time.Time {
	fromDate := dateutil.CalendarDayUTC(from)
	y, m, _ := fromDate.Date()
	cand := time.Date(y, m, clampDay(y, m, dueDay), 0, 0, 0, 0, time.UTC)
	if cand.Before(fromDate) {
		ny, nm := y, m+1
		if nm > time.December {
			ny, nm = y+1, time.January
		}
		cand = time.Date(ny, nm, clampDay(ny, nm, dueDay), 0, 0, 0, 0, time.UTC)
	}
	return cand
}

// clampDay limits day to the number of days in the given month.
func clampDay(year int, month time.Month, day int) int {
	if max := daysInMonth(year, month); day > max {
		return max
	}
	if day < 1 {
		return 1
	}
	return day
}

// daysInMonth returns the number of days in the given month.
func daysInMonth(year int, month time.Month) int {
	switch month {
	case time.April, time.June, time.September, time.November:
		return 30
	case time.February:
		if year%4 == 0 && (year%100 != 0 || year%400 == 0) {
			return 29
		}
		return 28
	case time.January, time.March, time.May, time.July, time.August, time.October, time.December:
		return 31
	default:
		return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	}
}
