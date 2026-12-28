// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// Open is the first payment on a debt that is still to be made, as it is booked when its rest is paid on its day.
type Open struct {
	// Due is its day, and Day the day of the month to count the others from.
	Due time.Time
	Day int
	// MoreMonths and Ahead are those of payoff.Loan. Rates are the yearly rates of the months that a payment on a loan
	// is charged for, when its entries say which.
	MoreMonths int
	Rates      []float64 // float: as the account stores them
	Ahead      int64
	// Includes are the taxes and insurance that are booked with it.
	Includes int64
	// Lines are the open due dates of its month, as Bills lists them. On is the last of them and At the day on which
	// the first is paid: today when it is late. Without any the payment is on Due. All are from Begin.
	Lines  []Line
	On, At time.Time
	// Interest is what is booked with the payments of its month, when that was worked out by booking them. An entry for
	// taxes and insurance that comes on another day with them changes it.
	Interest *int64
}

// restated is what the interest that is booked with the payment differs from that of its months at the rate of t.
func (o Open) restated(t Terms) (int64, error) {
	if o.Interest == nil && len(o.Rates) == 0 {
		return 0, nil
	}
	interest, err := Interest(t.Owed, t.APR, 1+t.MoreMonths)
	if err != nil {
		return 0, err
	}
	if o.Interest != nil {
		return *o.Interest - interest, nil
	}
	charged, err := InterestAt(t.Owed, o.Rates)
	return charged - interest, err
}

// levelPayment is the payment that pays the debt off by the end of its term, from this one on.
func (o Open) levelPayment(t Terms) (int64, error) {
	rates := o.Rates
	if rates == nil {
		rates = slices.Repeat([]float64{t.APR}, max(0, 1+t.MoreMonths))
	}
	first, err := payoff.MonthsAt(rates)
	if err != nil {
		return 0, err
	}
	return payoff.LevelPaymentAfter(t.Owed, t.APR, t.Term(), first)
}

// Opening returns the first payment on a debt that is still to be made. each is what is paid every month, from
// EachMonth, and skipped how many due dates before this one are done but may have no interest yet. It is for a debt that
// no bill asks for, because nobody saved a payment. Begin is for all others.
func (h Household) Opening(account domain.Account, each money.Money, due time.Time, day, skipped int) (Open, error) {
	out := Open{Due: due, Day: day, MoreMonths: skipped, Includes: Includes(account)}
	var book *Book
	var rows []domain.Transaction
	outside := false
	today, on := dateutil.CalendarDayUTC(h.Today), dateutil.CalendarDayUTC(due)
	if on.Before(today) {
		on = today
	}
	if account.IsInstallment() {
		rows = slices.DeleteFunc(slices.Clone(h.Rows(account.ID)), func(row domain.Transaction) bool {
			return dateutil.CalendarDayUTC(row.Date).After(today)
		})
		book = NewBook(account, rows, h.now()).AskedBy(&h)
		if outside = book.paidOutside(rows); !outside {
			var err error
			if out.Rates, err = book.ratesOn(on); err != nil {
				return Open{}, err
			}
			out.MoreMonths = len(out.Rates) - 1
		}
	}
	if account.DueDayOfMonth <= 0 || !each.IsPositive() {
		return out, nil
	}
	as := account
	as.MinPayment = each
	rest, err := h.restApart(bills.Bill{AccountID: account.ID, Amount: as.PaymentOn(due), DueDate: due})
	if err != nil {
		return out, err
	}
	if !rest.IsPositive() { // a bill asks for more than the debt itself
		rest = each
	}
	if book != nil {
		pays := rest.Amount
		if payments, err := h.Payments(account); err != nil {
			return Open{}, err
		} else if payments.known && payments.owed > 0 && pays >= payments.owed { // the last one
			if _, pays, _, err = h.noMore(account, rows, &planned{day: on}, pays, 0); err != nil {
				return Open{}, err
			}
		}
		if hasIncluded(account) {
			interest := int64(0)
			if _, out.Includes, interest, err = h.bookedWith(account, rows, planned{day: on}, pays, 0); err != nil {
				return Open{}, err
			}
			if !outside {
				out.Interest = &interest
			}
		} else {
			out.Includes = 0
		}
	}
	// What the rest takes off the debt, against what a whole payment does.
	out.Ahead, err = money.Sub(max(0, each.Amount-Includes(account)), rest.Amount-out.Includes)
	return out, err
}

// paidOutside reports whether the last payment on a loan is an expense that was linked to it and never lowered it.
// No interest was booked with that one, so the entries do not say what the next one is charged.
func (b *Book) paidOutside(rows []domain.Transaction) bool {
	last := time.Time{}
	for _, row := range b.Rows {
		if at := dateutil.CalendarDayUTC(row.Date); b.IsPayment(&row) && at.After(last) {
			last = at
		}
	}
	return slices.ContainsFunc(rows, func(row domain.Transaction) bool {
		return row.AccountID != b.Account.ID && dateutil.CalendarDayUTC(row.Date).After(last)
	})
}

// ratesOn returns the yearly rate of each month of interest that a payment is charged for which is made on a day after
// all others: none when its month has a payment, its interest or the lender's own charge already.
func (b *Book) ratesOn(day time.Time) ([]float64, error) { // float: the rates as the account stores them
	day = dateutil.CalendarDayUTC(day)
	if day.Before(b.Confirmed) || b.paysIn(MonthOf(day), nil) || b.Find(ShareID(InterestPrefix, b.Account.ID, day)) >= 0 {
		return nil, nil
	}
	owed, rates, err := b.charge(day)
	if err != nil {
		return nil, err
	}
	amount, err := InterestAt(owed, rates)
	if err == nil && amount > 0 && b.Charged(day, -amount) {
		return nil, nil
	}
	return rates, err
}
