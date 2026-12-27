// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// A payment lowers a loan by its whole amount, so the part of it that is interest, and the part that
// is taxes and insurance, are entries of their own on the loan (#561). Their ids start with these, and
// the loan and the month follow.
const (
	InterestPrefix = "loan-interest-"
	IncludedPrefix = "loan-included-"
)

// ShareID is the id of such an entry, so that the same month is never booked twice.
func ShareID(prefix, accountID string, day time.Time) string {
	return prefix + accountID + "-" + MonthOf(day)
}

// MonthOf is the calendar month of a day, as in "2026-05".
func MonthOf(day time.Time) string { return dateutil.CalendarDayUTC(day).Format("2006-01") }

// Book is one loan with its entries, for working out which part of a payment is no repayment.
type Book struct {
	Account domain.Account
	// Rows are the entries of this loan.
	Rows []domain.Transaction
	// Confirmed is the day somebody last said what is owed, or zero.
	Confirmed  time.Time
	convention reconcile.Convention
	// lowered are the payments that a change made smaller.
	lowered map[string]bool
}

// NewBook returns the book of a loan. rows may hold entries of other accounts as well. now is the
// kernel's clock.
func NewBook(account domain.Account, rows []domain.Transaction, now time.Time) *Book {
	b := &Book{Account: account, convention: reconcile.ConventionFor(account)}
	if !account.BalanceAsOf.IsZero() {
		b.Confirmed = dateutil.RecordedDay(account.BalanceAsOf, now)
	}
	for _, match := range account.Reconciliations {
		if through := dateutil.CalendarDayUTC(match.Through()); through.After(b.Confirmed) {
			b.Confirmed = through
		}
	}
	for _, row := range rows {
		if row.AccountID == account.ID {
			b.Rows = append(b.Rows, row)
		}
	}
	return b
}

// Stated is what an entry does to the balance as a person reads it: a payment is positive.
func (b *Book) Stated(row domain.Transaction) int64 {
	return reconcile.Stated(row.Amount.Amount, b.convention)
}

// Stored is the amount of an entry on this loan that does that to the balance.
func (b *Book) Stored(stated int64) money.Money {
	return money.New(reconcile.Stored(stated, b.convention), b.Account.Currency)
}

// Find returns the place of an entry in Rows, or -1.
func (b *Book) Find(id string) int {
	return slices.IndexFunc(b.Rows, func(row domain.Transaction) bool { return row.ID == id })
}

// IsPayment reports whether an entry is money that was transferred to the loan.
func (b *Book) IsPayment(row *domain.Transaction) bool {
	return row != nil && row.AccountID == b.Account.ID && row.IsTransfer() && b.Stated(*row) > 0
}

// IsCharge reports whether an entry is something the lender charged, as opposed to what is booked here.
func (b *Book) IsCharge(row domain.Transaction) bool {
	return row.AccountID == b.Account.ID && !row.IsTransfer() && b.Stated(row) < 0 && !row.IsBalanceCheckpoint() &&
		!strings.HasPrefix(row.ID, reconcile.AdjustmentPrefix) &&
		!strings.HasPrefix(row.ID, InterestPrefix) && !strings.HasPrefix(row.ID, IncludedPrefix)
}

// Charged reports whether the month of a day has a charge of about that size: half of it to double.
// stated is below zero.
func (b *Book) Charged(day time.Time, stated int64) bool {
	return slices.ContainsFunc(b.Rows, func(row domain.Transaction) bool {
		is := b.Stated(row)
		return MonthOf(row.Date) == MonthOf(day) && b.IsCharge(row) && is <= stated-is && is-stated >= stated
	})
}

// Interest is what was owed before a payment for the whole months since the one before it, or since
// the debt was confirmed, and for one month at least. An unknown rate gives none.
func (b *Book) Interest(payment domain.Transaction) (int64, error) {
	day := dateutil.CalendarDayUTC(payment.Date)
	apr, known := b.Account.RateAPROn(day)
	if !known || apr <= 0 {
		return 0, nil
	}
	before, err := ledger.BalanceThrough(b.Account, b.Rows, day.AddDate(0, 0, -1))
	if err != nil {
		return 0, err
	}
	owed, err := money.Neg(reconcile.Stated(before.Amount, b.convention))
	if err != nil {
		return 0, err
	}
	months := 1
	if since := b.since(day); !since.IsZero() {
		months = max(1, Months(since, day))
	}
	// The lender's own charge of a month between is owed already.
	if months > 1 {
		month, err := Interest(owed, apr, 1)
		if err != nil {
			return 0, err
		}
		for first, back := monthBefore(day), months-1; back > 0; first, back = monthBefore(first), back-1 {
			if b.Charged(first, -month) {
				months--
			}
		}
	}
	return Interest(owed, apr, months)
}

// since is the day of the last payment before a day, or the one on which the debt was confirmed when that
// was later. It is zero without either.
func (b *Book) since(day time.Time) time.Time {
	since := b.Confirmed
	for _, row := range b.Rows {
		if at := dateutil.CalendarDayUTC(row.Date); b.IsPayment(&row) && at.Before(day) && at.After(since) {
			since = at
		}
	}
	return since
}

// monthBefore is the first day of the month before that of a day.
func monthBefore(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month()-1, 1, 0, 0, 0, 0, time.UTC)
}

// Included is the part of a payment for taxes and insurance. A payment smaller than the regular one is
// something extra on the loan and has none, unless it is the last one: it pays all that is owed, with its interest,
// and the taxes and insurance on top.
func (b *Book) Included(payment domain.Transaction) int64 {
	part := b.Account.PaymentIncludes
	if part == nil || b.Stated(payment) < max(b.Account.MinPayment.Amount, part.Amount) && !b.isLast(payment, part.Amount) {
		return 0
	}
	return part.Amount
}

// isLast reports whether a payment pays off the loan and what is included on top.
func (b *Book) isLast(payment domain.Transaction, included int64) bool {
	paid := b.Stated(payment)
	if included <= 0 || paid <= included {
		return false
	}
	day, share := dateutil.CalendarDayUTC(payment.Date), ShareID(IncludedPrefix, b.Account.ID, payment.Date)
	rest := slices.DeleteFunc(slices.Clone(b.Rows), func(row domain.Transaction) bool { return row.ID == payment.ID || row.ID == share })
	left, err := ledger.BalanceThrough(b.Account, rest, day)
	if err != nil {
		return false
	}
	owed := -reconcile.Stated(left.Amount, b.convention)
	if owed <= 0 || owed > paid-included {
		return false
	}
	interest := int64(0)
	if without := (&Book{Account: b.Account, Rows: rest, Confirmed: b.Confirmed, convention: b.convention}); b.Find(ShareID(InterestPrefix, b.Account.ID, day)) < 0 {
		entry, err := without.bookFor(InterestPart, payment, nil)
		if err != nil {
			return false
		}
		if entry != nil {
			interest = -b.Stated(*entry)
		}
	}
	return interest <= paid-included-owed
}

// includedStill is Included, also for a payment from before the regular one was raised. That was a regular
// payment when it was made, and its entry says what it contained. Lenders raise a payment with the taxes, and
// all taxes of the years before would be gone otherwise. A payment of less than half is something extra.
func (b *Book) includedStill(payment domain.Transaction) int64 {
	if part := b.Included(payment); part > 0 {
		return part
	}
	if b.Account.PaymentIncludes == nil || !b.Account.PaymentIncludes.IsPositive() || b.lowered[payment.ID] ||
		b.Stated(payment) < b.Account.MinPayment.Amount-b.Stated(payment) {
		return 0
	}
	at := dateutil.CalendarDayUTC(payment.Date)
	for _, row := range b.Rows {
		if strings.HasPrefix(row.ID, IncludedPrefix+b.Account.ID+"-") && dateutil.CalendarDayUTC(row.Date).Equal(at) {
			if part := -b.Stated(row); part > 0 && part <= b.Stated(payment) {
				return part
			}
		}
	}
	return 0
}

// Missing is the interest of the payments since the debt was confirmed that was never booked, up to
// today. Payments that were saved before their interest was an entry of its own lack it, and what is
// owed is that much higher than the balance says. A month that already had a payment on or before the
// confirmed day is already covered by that confirmation, matching loans/booking.go's once-per-month rule.
func (b *Book) Missing(today time.Time) (int64, error) {
	today = dateutil.CalendarDayUTC(today)
	confirmedMonth := map[string]bool{}
	var payments []domain.Transaction
	for _, row := range b.Rows {
		if !b.IsPayment(&row) {
			continue
		}
		at := dateutil.CalendarDayUTC(row.Date)
		if !at.After(b.Confirmed) {
			confirmedMonth[MonthOf(at)] = true
			continue
		}
		if !at.After(today) {
			payments = append(payments, row)
		}
	}
	slices.SortStableFunc(payments, func(x, y domain.Transaction) int { return x.Date.Compare(y.Date) })
	// What is found is owed from then on, so it bears interest as well.
	full := *b
	full.Rows = slices.Clone(b.Rows)
	total := int64(0)
	for i, payment := range payments {
		month := MonthOf(payment.Date)
		if confirmedMonth[month] || i > 0 && MonthOf(payments[i-1].Date) == month || b.Find(ShareID(InterestPrefix, b.Account.ID, payment.Date)) >= 0 {
			continue
		}
		amount, err := full.Interest(payment)
		if err != nil {
			return 0, err
		}
		if amount <= 0 || b.Charged(payment.Date, -amount) {
			continue
		}
		if total, err = money.Add(total, amount); err != nil {
			return 0, err
		}
		full.Rows = append(full.Rows, domain.Transaction{AccountID: b.Account.ID, Date: payment.Date, Amount: b.Stored(-amount)})
	}
	return total, nil
}
