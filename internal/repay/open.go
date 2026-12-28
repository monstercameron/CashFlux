// SPDX-License-Identifier: MIT

package repay

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Open is the first payment on a debt that is still to be made, as it is booked when its rest is paid on its day.
type Open struct {
	// Due is its day, and Day the day of the month to count the others from.
	Due time.Time
	Day int
	// MoreMonths and Ahead are those of payoff.Loan.
	MoreMonths int
	Ahead      int64
	// Includes are the taxes and insurance that are booked with it.
	Includes int64
	// Lines are the open due dates of its month, as Bills lists them. On is the last of them and At the day on which
	// the first is paid: today when it is late. Without any the payment is on Due. All are from Begin.
	Lines  []Line
	On, At time.Time
}

// Opening returns the first payment on a debt that is still to be made. each is what is paid every month, from
// EachMonth, and skipped how many due dates before this one are done but may have no interest yet. It is for a debt that
// no bill asks for, because nobody saved a payment. Begin is for all others.
func (h Household) Opening(account domain.Account, each money.Money, due time.Time, day, skipped int) (Open, error) {
	out := Open{Due: due, Day: day, MoreMonths: skipped, Includes: Includes(account)}
	var book *Book
	var rows []domain.Transaction
	today, on := dateutil.CalendarDayUTC(h.Today), dateutil.CalendarDayUTC(due)
	if on.Before(today) {
		on = today
	}
	if account.IsInstallment() {
		rows = slices.DeleteFunc(slices.Clone(h.Rows(account.ID)), func(row domain.Transaction) bool {
			return dateutil.CalendarDayUTC(row.Date).After(today)
		})
		book = NewBook(account, rows, h.now()).AskedBy(&h)
		if !book.paidOutside(rows) {
			months, err := book.MonthsOn(on)
			if err != nil {
				return Open{}, err
			}
			out.MoreMonths = months - 1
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
			if _, pays, _, err = h.noMore(account, rows, on, pays, 0); err != nil {
				return Open{}, err
			}
		}
		if out.Includes, err = book.includedWith(on, pays); err != nil {
			return Open{}, err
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

// includedWith returns the taxes and insurance that are booked when an amount is paid on a day.
func (b *Book) includedWith(day time.Time, amount int64) (int64, error) {
	if !hasIncluded(b.Account) {
		return 0, nil
	}
	after := *b
	payment := domain.Transaction{ID: "~next", AccountID: b.Account.ID, TransferAccountID: "~next", Date: day, Amount: b.Stored(amount)}
	after.Rows = append(slices.Clone(b.Rows), payment)
	done, err := after.Follow(IncludedPart, []Change{{After: &payment}}, Scope{})
	sum := int64(0)
	for _, booked := range done {
		if booked.Before != nil {
			sum += b.Stated(*booked.Before)
		}
		if booked.After != nil {
			sum -= b.Stated(*booked.After)
		}
	}
	return sum, err
}

// MonthsOn returns for how many months of interest a payment is charged that is made on a day after all others:
// for none when its month has a payment, its interest or the lender's own charge already.
func (b *Book) MonthsOn(day time.Time) (int, error) {
	day = dateutil.CalendarDayUTC(day)
	if day.Before(b.Confirmed) || b.paysIn(MonthOf(day), nil) || b.Find(ShareID(InterestPrefix, b.Account.ID, day)) >= 0 {
		return 0, nil
	}
	owed, apr, months, err := b.charge(day)
	if err != nil || apr <= 0 {
		return 1, err
	}
	amount, err := Interest(owed, apr, months)
	if err == nil && amount > 0 && b.Charged(day, -amount) {
		return 0, nil
	}
	return months, err
}
