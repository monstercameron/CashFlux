// SPDX-License-Identifier: MIT

package domain

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PastAmount is the amount that a recurring item had before somebody changed it. What was due while it held
// is compared with it, and not with the amount that came later.
type PastAmount struct {
	// Until is the last day on which it held.
	Until  time.Time   `json:"until"`
	Amount money.Money `json:"amount"`
}

// PastPayment is the monthly payment that a debt had before somebody changed it, and what it contained that
// pays for something else than the debt.
type PastPayment struct {
	// Until is the last day on which it held.
	Until    time.Time    `json:"until"`
	Amount   money.Money  `json:"amount"`
	Includes *money.Money `json:"includes,omitempty"`
}

// AmountOn returns the amount of the payment that the rhythm puts on scheduled: the one that held on the day
// on which it is due.
func (r Recurring) AmountOn(scheduled time.Time) money.Money {
	if len(r.PastAmounts) > 0 {
		day := dateutil.CalendarDayUTC(r.DayOf(scheduled))
		for _, past := range r.PastAmounts {
			if !day.After(dateutil.CalendarDayUTC(past.Until)) {
				if past.Amount.Currency == "" { // only a damaged file has one that does not say it
					past.Amount.Currency = r.Amount.Currency
				}
				return past.Amount
			}
		}
	}
	return r.Amount
}

// amountsFor returns the past amounts for when the payment of a day is due on another day: the amount that held on day
// holds on to as well. No other payment lies between the two, so none of them gets another amount.
func (r Recurring) amountsFor(day, to time.Time) []PastAmount {
	day, to = dateutil.CalendarDayUTC(day), dateutil.CalendarDayUTC(to)
	var out []PastAmount
	for _, past := range r.PastAmounts {
		until := dateutil.CalendarDayUTC(past.Until)
		switch before := until.Before(day); {
		case before && !until.Before(to):
			past.Until = to.AddDate(0, 0, -1)
		case !before && until.Before(to):
			past.Until = to
		}
		if n := len(out); n == 0 || past.Until.After(out[n-1].Until) {
			out = append(out, past)
		}
	}
	return out
}

// For returns the item as it is for the payment that the rhythm puts on scheduled: with the amount of that one.
func (r Recurring) For(scheduled time.Time) Recurring {
	r.Amount = r.AmountOn(scheduled)
	return r
}

// KeepAmount returns the item with the amount that it had before added to the past ones. until is the last day
// on which that one held. It adds nothing when no payment was due in that time, as when somebody corrects the
// amount of a new bill, and forgets the past when a bill turns into income. The due dates that are dealt with
// count as well: which one a payment was for is worked out from what each of them asked for.
func (r Recurring) KeepAmount(before Recurring, until time.Time) Recurring {
	r.PastAmounts = before.PastAmounts
	if r.Amount == before.Amount || before.Amount.IsZero() {
		return r
	}
	if r.Amount.IsNegative() != before.Amount.IsNegative() {
		r.PastAmounts = nil
		return r
	}
	until = dateutil.CalendarDayUTC(until)
	from := dateutil.CalendarDayUTC(before.CreatedAt)
	if before.CreatedAt.IsZero() { // from before the app kept that day
		from = dateutil.CalendarDayUTC(before.NextDue)
	}
	if n := len(before.PastAmounts); n > 0 {
		if next := dateutil.CalendarDayUTC(before.PastAmounts[n-1].Until).AddDate(0, 0, 1); next.After(from) {
			from = next
		}
	}
	if before.NextDue.IsZero() || until.Before(from) || len(before.Payments(from, endOf(until))) == 0 {
		return r
	}
	n := len(before.PastAmounts)
	r.PastAmounts = append(before.PastAmounts[:n:n], PastAmount{Until: until, Amount: before.Amount})
	return r
}

// PaymentOn returns the monthly payment of a debt that held on a day.
func (a Account) PaymentOn(day time.Time) money.Money {
	if past, ok := a.pastPayment(day); ok {
		return past.Amount
	}
	return a.MinPayment
}

// IncludesOn returns what the monthly payment of a debt that held on a day contained for something else, or nil.
func (a Account) IncludesOn(day time.Time) *money.Money {
	if past, ok := a.pastPayment(day); ok {
		return past.Includes
	}
	return a.PaymentIncludes
}

func (a Account) pastPayment(day time.Time) (PastPayment, bool) {
	if len(a.PastPayments) == 0 {
		return PastPayment{}, false
	}
	day = dateutil.CalendarDayUTC(day)
	for _, past := range a.PastPayments {
		if !day.After(dateutil.CalendarDayUTC(past.Until)) {
			return past, true
		}
	}
	return PastPayment{}, false
}

// SamePayment reports whether two states of a debt have the same monthly payment with the same in it.
func (a Account) SamePayment(b Account) bool {
	same := a.PaymentIncludes == b.PaymentIncludes ||
		a.PaymentIncludes != nil && b.PaymentIncludes != nil && *a.PaymentIncludes == *b.PaymentIncludes
	return same && a.MinPayment == b.MinPayment
}

// SameDebt reports whether two states of an account are the same kind of debt in the same currency, so that a
// payment of one means something for the other.
func (a Account) SameDebt(b Account) bool {
	return a.IsLiability() && b.IsLiability() && a.IsInstallment() == b.IsInstallment() && a.Currency == b.Currency
}

// KeepPayment returns the account with the monthly payment that it had before added to the past ones. until is
// the last day on which that one held. One of zero says that nobody had saved any, and that any payment was
// that of its month. It adds nothing when no payment day was in the time since the one before it.
func (a Account) KeepPayment(before Account, until time.Time) Account {
	if !a.SameDebt(before) {
		a.PastPayments = nil
		return a
	}
	a.PastPayments = before.PastPayments
	n := len(before.PastPayments)
	if a.SamePayment(before) {
		return a
	}
	until = dateutil.CalendarDayUTC(until)
	if n > 0 {
		last := dateutil.CalendarDayUTC(before.PastPayments[n-1].Until)
		if !until.After(last) || before.DueDayOfMonth > 0 && !lastOnDay(before.DueDayOfMonth, until).After(last) {
			return a
		}
	}
	a.PastPayments = append(before.PastPayments[:n:n], PastPayment{Until: until, Amount: before.MinPayment, Includes: before.PaymentIncludes})
	return a
}

// lastOnDay is the last day up to another one that falls on a day of the month, or on the end of a shorter one.
func lastOnDay(day int, until time.Time) time.Time {
	if at := monthDate(until, 0, day); !at.After(until) {
		return at
	}
	return monthDate(until, -1, day)
}
