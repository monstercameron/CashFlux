// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringview"
)

// records is what the queries read: the list of what falls due that every page shares.
type records struct {
	dues.Book
	now      time.Time
	unbooked unbooked
}

func (s service) read(r kernel.Reader) (records, error) {
	now := s.k.Now()
	book, err := dues.Read(r, now)
	if err != nil {
		return records{}, err
	}
	open, err := readUnbooked(r, book.Items, book.Settled, book.Today)
	return records{Book: book, now: now, unbooked: open}, err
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

// sums are what items come to by month and by year. The monthly total is rounded once from the
// yearly sum so that rounding errors do not accumulate across items (#573).
type sums struct{ year total }

func (b records) sums() *sums {
	return &sums{year: total{sum: money.Zero(b.base())}}
}

func (s *sums) add(item Item) error {
	return s.year.add(item.Year, item.Amount.Currency)
}

func (s *sums) regular() (Regular, error) {
	year := s.year.total()
	month, err := recurringview.Monthly(year.Amount)
	if err != nil {
		return Regular{}, err
	}
	return Regular{Month: kernel.Total{Amount: month, Missing: year.Missing}, Year: year}, nil
}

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
