// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

// records is what the queries read: the list of what falls due that every page shares.
type records struct {
	dues.Book
	now time.Time
}

func (s service) read(r kernel.Reader) (records, error) {
	now := s.k.Now()
	book, err := dues.Read(r, now)
	return records{Book: book, now: now}, err
}

func (b records) base() string { return b.Rates.Base }

// next returns the first due date of an item that somebody may ask about: the one it is behind with, or
// the first one from today on when nobody has to act on those that have passed. It is zero when there
// is none, because the item was cancelled.
func (b records) next(item domain.Recurring) (time.Time, error) {
	item, err := b.atNext(item)
	if err != nil || item.Ended(item.NextDue) {
		return time.Time{}, err
	}
	return item.DayOf(item.NextDue), nil
}

// atNext returns an item with its next due date on that payment.
func (b records) atNext(item domain.Recurring) (domain.Recurring, error) {
	item, err := b.Next(item)
	if err != nil {
		return item, err
	}
	nobodyActs := item.Autopay || !item.Amount.IsNegative()
	for range maxDates {
		if !nobodyActs || item.NextDue.IsZero() || !item.DayOf(item.NextDue).Before(b.Today) {
			break
		}
		if item, err = b.Next(item.Advance()); err != nil {
			return item, err
		}
	}
	return item, nil
}

// toPost counts what PostDue would book.
func (b records) toPost() (int, error) {
	count := 0
	for _, item := range b.Items {
		if item.Paused || !item.Autopost || item.AccountID == "" || item.NextDue.IsZero() {
			continue
		}
		for _, p := range item.OpenPayments(time.Time{}, b.Today) {
			done, err := b.Settled(bills.RecurringBill(item.ID), p.Scheduled)
			if err != nil {
				return 0, err
			}
			if !done {
				count++
			}
		}
	}
	return count, nil
}

// sums are what items come to by month and by year.
type sums struct{ month, year total }

func (b records) sums() *sums {
	zero := total{sum: money.Zero(b.base())}
	return &sums{month: zero, year: zero}
}

func (s *sums) add(item Item) error {
	if err := s.month.add(item.Month, item.Amount.Currency); err != nil {
		return err
	}
	return s.year.add(item.Year, item.Amount.Currency)
}

func (s *sums) regular() Regular { return Regular{Month: s.month.total(), Year: s.year.total()} }

// total adds up converted amounts and names the currencies of those that could not be converted.
type total struct {
	sum     money.Money
	missing []string
}

// add includes the size of an amount.
func (t *total) add(value *money.Money, code string) error {
	if value == nil {
		t.missing = append(t.missing, code)
		return nil
	}
	size, err := value.AbsChecked()
	if err != nil {
		return err
	}
	t.sum, err = t.sum.Add(size)
	return err
}

func (t total) total() kernel.Total {
	slices.Sort(t.missing)
	return kernel.Total{Amount: t.sum, Missing: slices.Compact(t.missing)}
}
