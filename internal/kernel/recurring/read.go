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
	item, err := b.Next(item)
	if err != nil {
		return time.Time{}, err
	}
	nobodyActs := item.Autopay || !item.Amount.IsNegative()
	for range maxDates {
		if !nobodyActs || item.NextDue.IsZero() || !item.NextDue.Before(b.Today) {
			break
		}
		if item, err = b.Next(item.Advance()); err != nil {
			return time.Time{}, err
		}
	}
	if item.Ended(item.NextDue) {
		return time.Time{}, nil
	}
	return item.NextDue, nil
}

// ours describes the dues of the shared list as this area shows them.
func (b records) ours(list []dues.Due) []Due {
	out := make([]Due, 0, len(list))
	for _, d := range list {
		out = append(out, Due{Due: d})
	}
	return out
}

// toPost counts what PostDue would book.
func (b records) toPost() (int, error) {
	count := 0
	for _, item := range b.Items {
		if item.Paused || !item.Autopost || item.AccountID == "" || item.NextDue.IsZero() {
			continue
		}
		for _, due := range item.DueDates(item.NextDue, b.Today) {
			done, err := b.Settled(bills.RecurringBill(item.ID), due)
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
