// SPDX-License-Identifier: MIT

package recurring

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

type deletedBooking struct {
	key    string
	itemID string
	due    time.Time
}

// reopenBooked clears the booking and paid mark for any recurring payment whose booked transaction
// was deleted, rewinds NextDue when the bill is still live, and lets go of the due date in history
// when a spread bill is already stopped. Undo restores the exact previous bytes because reactions
// do not run on Undo. WasSet still sees the cleared BookedKey, so PostDue never re-books it.
func reopenBooked(tx *kernel.Tx, gone map[string]bool) error {
	found, err := deletedBookings(tx, gone)
	if err != nil || len(found) == 0 {
		return err
	}
	for _, b := range found {
		if err := kernel.ClearValue(tx, kernel.Values, b.key); err != nil {
			return err
		}
	}
	if err := unmarkPaid(tx, found); err != nil {
		return err
	}
	// Latest first, so NextDue can rewind across several deleted bookings in one command.
	slices.SortFunc(found, func(a, b deletedBooking) int { return b.due.Compare(a.due) })
	known, err := readDates(tx)
	if err != nil {
		return err
	}
	cancelled, err := kernel.List(tx, kernel.Cancellations)
	if err != nil {
		return err
	}
	for _, b := range found {
		if err := reopenOneBooked(tx, known, cancelled, b); err != nil {
			return err
		}
	}
	return nil
}

func deletedBookings(tx *kernel.Tx, gone map[string]bool) ([]deletedBooking, error) {
	names, err := kernel.Names(tx, kernel.Values)
	if err != nil {
		return nil, err
	}
	var out []deletedBooking
	for _, key := range names {
		itemID, due, ok := bills.BookedOf(key)
		if !ok {
			continue
		}
		if matchesBooking(tx, key, itemID, due, gone) {
			out = append(out, deletedBooking{key: key, itemID: itemID, due: dateutil.CalendarDayUTC(due)})
		}
	}
	return out, nil
}

func matchesBooking(tx *kernel.Tx, key, itemID string, due time.Time, gone map[string]bool) bool {
	bookingID := bills.BookingID(itemID, due)
	for _, side := range []string{"transaction", "out", "in"} {
		if gone[transfer.RowID(bookingID, side)] {
			return true
		}
	}
	raw, ok, err := kernel.Value(tx, kernel.Values, key)
	if err != nil || !ok || raw == "" {
		return false
	}
	var rows []domain.Transaction
	if json.Unmarshal([]byte(raw), &rows) != nil {
		return false
	}
	return slices.ContainsFunc(rows, func(r domain.Transaction) bool { return gone[r.ID] })
}

func unmarkPaid(tx *kernel.Tx, found []deletedBooking) error {
	raw, err := kernelread.MarkedPaid(tx)
	if err != nil || raw == "" {
		return err
	}
	paid, err := bills.Paid(raw)
	if err != nil {
		return err
	}
	changed := false
	for _, b := range found {
		key := domain.OccurrenceKey(bills.RecurringBill(b.itemID), b.due)
		if at, ok := paid[key]; ok && !bills.Skipped(at) {
			delete(paid, key)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if len(paid) == 0 {
		return kernel.ClearValue(tx, kernel.Values, bills.PaidKey)
	}
	encoded, err := json.Marshal(paid)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, bills.PaidKey, string(encoded))
}

func reopenOneBooked(tx *kernel.Tx, known dates, cancelled []domain.SubscriptionCancellation, b deletedBooking) error {
	item, exists, err := kernel.Get(tx, kernel.Recurring, b.itemID)
	if err != nil || !exists {
		return err
	}
	item = kernelread.ByDay(item)
	changed := false
	if item.RemovedOn.IsZero() && b.due.Before(item.NextDue) && len(item.DueDates(b.due, b.due)) > 0 {
		back := item.DueOn(b.due)
		next, err := known.Next(back.Advance())
		if err != nil {
			return err
		}
		if !next.NextDue.Before(item.NextDue) {
			item.NextDue = b.due
			changed = true
		}
	}
	marked := cancelwatch.Mark([]domain.Recurring{item}, cancelled)[0]
	if letGoStopped(&item, marked, b.due, tx.Today()) {
		changed = true
	}
	if !changed {
		return nil
	}
	return kernel.Put(tx, kernel.Recurring, item)
}

// letGoStopped releases a deleted payment's due date from history when the bill is already
// paused, cancelled, or removed, so the money set aside for it is freed instead of staying stuck.
func letGoStopped(item *domain.Recurring, marked domain.Recurring, due, today time.Time) bool {
	if !item.EverSpread() || marked.Active() {
		return false
	}
	if _, owned := domain.BillVersions(item.History).OwnerOf(due); !owned {
		return false
	}
	yesterday := dateutil.CalendarDayUTC(today).AddDate(0, 0, -1)
	if n := len(item.History); n > 0 && item.History[n-1].Until.Equal(yesterday) {
		if slices.ContainsFunc(item.History[n-1].LetGo, due.Equal) {
			return false
		}
		item.History[n-1].LetGo = append(item.History[n-1].LetGo, due)
		return true
	}
	entry := domain.BillVersion{
		Until:      yesterday,
		Amount:     marked.Amount,
		Cadence:    marked.Cadence,
		CategoryID: marked.CategoryID,
		AccountID:  marked.AccountID,
		Stopped:    true,
		Spread:     false,
		LetGo:      []time.Time{due},
	}
	item.History = append(slices.Clip(item.History), entry)
	return true
}
