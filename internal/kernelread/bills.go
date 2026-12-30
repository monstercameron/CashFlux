// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// Recurring returns the bills, subscriptions and income that repeat, without removed ones and with
// those marked that somebody cancelled. Whoever asks an item whether it is in use or when it is due
// reads it here, because the stored item does not know that it was cancelled or should be hidden.
func Recurring(r kernel.Reader) ([]domain.Recurring, error) {
	items, err := RecurringWithRemoved(r)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(item domain.Recurring) bool { return !item.RemovedOn.IsZero() }), nil
}

// RecurringWithRemoved returns all recurring items including soft-removed ones (still marked when
// cancelled). It is only for calculations that must keep past months unchanged after a bill is removed.
func RecurringWithRemoved(r kernel.Reader) ([]domain.Recurring, error) {
	items, err := kernel.List(r, kernel.Recurring)
	if err != nil {
		return nil, err
	}
	cancelled, err := kernel.List(r, kernel.Cancellations)
	if err != nil {
		return nil, err
	}
	return cancelwatch.Mark(items, cancelled), nil
}

// removedBills returns those that somebody removed.
func removedBills(r kernel.Reader) ([]domain.Recurring, error) {
	items, err := RecurringWithRemoved(r)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(item domain.Recurring) bool { return item.RemovedOn.IsZero() }), nil
}

// DueDates knows which due dates of bills are dealt with.
type DueDates struct {
	// booked reports whether there is a value under a key that remembers a booking, and payment returns an entry.
	booked  func(key string) (bool, error)
	payment func(id string) (domain.Transaction, bool, error)
	// Marked has the due dates that somebody marked as paid, by domain.OccurrenceKey.
	Marked map[string]int64
	// Matched has the transaction that pays a due date, by billmatch.Key: see bills.Matches.
	Matched map[string]string
	// Taken has every transaction that was matched to a due date. It pays no other one.
	Taken map[string]bool
}

// ReadDueDates loads them.
func ReadDueDates(r kernel.Reader) (DueDates, error) {
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return DueDates{}, err
	}
	return readDueDatesWithLinks(r, links)
}

// MarkedPaid returns the text under bills.PaidKey for the functions of bills, empty when nobody can read it.
func MarkedPaid(r kernel.Reader) (string, error) {
	return kernel.SavedBy(r, kernel.Values, bills.PaidKey, func(raw string) (string, error) {
		_, err := bills.Paid(raw)
		return raw, err
	})
}

func readDueDatesWithLinks(r kernel.Reader, links []domain.TxnLink) (DueDates, error) {
	raw, err := MarkedPaid(r)
	if err != nil {
		return DueDates{}, err
	}
	return DueDatesOf(raw, links, func(key string) (bool, error) {
		_, booked, err := kernel.Value(r, kernel.Values, key)
		return booked, err
	}, func(id string) (domain.Transaction, bool, error) { return kernel.Get(r, kernel.Transactions, id) })
}

// DueDatesOf is ReadDueDates for records that are not in the kernel, as while two devices combine theirs. raw is the
// value under bills.PaidKey.
func DueDatesOf(raw string, links []domain.TxnLink, booked func(key string) (bool, error), payment func(id string) (domain.Transaction, bool, error)) (DueDates, error) {
	matches := bills.MatchesOf(links)
	out := DueDates{booked: booked, payment: payment, Matched: matches.ByDue, Taken: matches.Taken}
	var err error
	if out.Marked, err = bills.Paid(raw); err != nil {
		return DueDates{}, err
	}
	return out, nil
}

// WithLookups returns a copy of d using the provided booked and payment functions so a cached
// DueDates never retains a closed query Reader.
func (d DueDates) WithLookups(booked func(key string) (bool, error), payment func(id string) (domain.Transaction, bool, error)) DueDates {
	d.booked = booked
	d.payment = payment
	return d
}

// Booked reports whether the app has booked a due date (cleared when the booked transaction is deleted).
func (d DueDates) Booked(itemID string, due time.Time) (bool, error) {
	return d.booked(bills.BookedKey(itemID, due))
}

// Settled reports whether nothing is left to do about a due date of a bill: somebody marked it as
// paid, a transaction was matched to it, or the app has booked it. It is a bills.Settled.
func (d DueDates) Settled(billID string, due time.Time) (bool, error) {
	if _, ok := d.Marked[domain.OccurrenceKey(billID, due)]; ok {
		return true, nil
	}
	item, repeats := bills.RecurringIDFromAccount(billID)
	if !repeats {
		return false, nil
	}
	if _, ok := d.Matched[billmatch.Key(item, due)]; ok {
		return true, nil
	}
	return d.Booked(item, due)
}

// SettledOn returns the day on which a Settled due date was paid or marked as paid, as the calendar at now's
// place has it. It is zero for one that was skipped, because then no payment is meant.
func (d DueDates) SettledOn(billID string, due, now time.Time) (time.Time, error) {
	at, marked := d.Marked[domain.OccurrenceKey(billID, due)]
	if marked && (bills.Skipped(at) || at == 0) {
		return time.Time{}, nil
	}
	if marked {
		return dateutil.CalendarDayUTC(time.Unix(at, 0).In(now.Location())), nil
	}
	item, repeats := bills.RecurringIDFromAccount(billID)
	if !repeats {
		return time.Time{}, nil
	}
	payment, there, err := d.payment(d.Matched[billmatch.Key(item, due)])
	if err != nil || !there {
		return time.Time{}, err
	}
	return dateutil.CalendarDayUTC(payment.Date), nil
}

// longestCatchUp bounds how many due dates one item can move past at once.
const longestCatchUp = 600

// Next returns item with its next due date moved past those that are dealt with.
func (d DueDates) Next(item domain.Recurring) (domain.Recurring, error) { return Next(item, d.Settled) }

// Next returns item with its next due date moved past those that are settled.
func Next(item domain.Recurring, settled bills.Settled) (domain.Recurring, error) {
	for range longestCatchUp {
		done, err := settled(bills.RecurringBill(item.ID), item.NextDue)
		if err != nil || !done {
			return item, err
		}
		item = item.Advance()
	}
	return item, nil
}

// ByDay returns item with its next due date as a plain day. Older versions stored a time with it.
func ByDay(item domain.Recurring) domain.Recurring {
	if !item.NextDue.IsZero() {
		item.NextDue = dateutil.CalendarDayUTC(item.NextDue)
	}
	return item
}

// NamedDay returns the day that names a payment of a bill, when it is asked for the day on which the
// payment is due. The two differ when somebody put the payment on another day.
func NamedDay(r kernel.Reader, billID string, day time.Time) (time.Time, error) {
	id, repeats := bills.RecurringIDFromAccount(billID)
	if !repeats {
		return day, nil
	}
	item, _, err := kernel.Get(r, kernel.Recurring, id)
	return item.ScheduledOn(day), err
}

// Payable knows what is still to be paid. Its Settled reports whether nothing is left to do about a due
// date of a bill: the function Settled says so, or the payment of the debt behind it was found, by
// Debts.Done. Its Rest is what is left of a bill that was paid in part. Whatever lists or adds up what
// is still to be paid asks here. now is the kernel's clock.
func Payable(r kernel.Reader, now time.Time) (repay.Household, error) {
	debts, err := ReadDebts(r, now)
	if err != nil {
		return repay.Household{}, err
	}
	return debts.bills, nil
}

// PayableFor is Payable for the book of a loan, and nil when nothing in it depends on the bills:
// interest follows due dates when the loan has a payment day, and taxes and insurance do too.
func PayableFor(r kernel.Reader, account domain.Account, now time.Time) (*repay.Household, error) {
	if !account.IsInstallment() || !repay.HasIncluded(account) && account.DueDayOfMonth <= 0 {
		return nil, nil
	}
	home, err := Payable(r, now)
	return &home, err
}

// Settled returns the question whether a due date of a bill is dealt with, as DueDates.Settled. It does
// not look for the payments of debts: it is for matching a payment to its bill and for booking one, and
// Payable is for everything else.
func Settled(r kernel.Reader) (bills.Settled, error) {
	known, err := ReadDueDates(r)
	if err != nil {
		return nil, err
	}
	return known.Settled, nil
}

// SpreadMatches returns bills.MatchesOf(links) plus the deterministic bookings of spread bills written by
// recurring.Pay and PostDue (marked under bills.PaidKey) whose transaction still exists. Links always win.
func SpreadMatches(r kernel.Reader, links []domain.TxnLink, items []domain.Recurring) (bills.Matches, error) {
	out := bills.MatchesOf(links)
	var smooth map[string]bool
	for _, item := range items {
		if item.EverSpread() {
			if smooth == nil {
				smooth = make(map[string]bool)
			}
			smooth[item.ID] = true
		}
	}
	if len(smooth) == 0 {
		return out, nil
	}
	raw, err := MarkedPaid(r)
	if err != nil {
		return bills.Matches{}, err
	}
	marked, err := bills.Paid(raw)
	if err != nil {
		return bills.Matches{}, err
	}
	for key, at := range marked {
		if bills.Skipped(at) {
			continue
		}
		billID, dueText, ok := strings.Cut(key, "|")
		if !ok {
			continue
		}
		itemID, repeats := bills.RecurringIDFromAccount(billID)
		if !repeats || !smooth[itemID] {
			continue
		}
		due, err := time.Parse(dateutil.Layout, dueText)
		if err != nil {
			continue
		}
		matchKey := billmatch.Key(itemID, due)
		if _, linked := out.ByDue[matchKey]; linked {
			continue
		}
		bookingID := bills.BookingID(itemID, due)
		for _, side := range []string{"transaction", "out"} {
			txnID := transfer.RowID(bookingID, side)
			if out.Taken[txnID] {
				continue
			}
			if _, exists, err := kernel.Get(r, kernel.Transactions, txnID); err != nil {
				return bills.Matches{}, err
			} else if exists {
				out.ByDue[matchKey] = txnID
				out.ByTxn[txnID] = bills.DueRef{RecurringID: itemID, Due: due}
				out.Taken[txnID] = true
				break
			}
		}
	}
	return out, nil
}
