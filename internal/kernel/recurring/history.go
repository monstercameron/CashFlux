// SPDX-License-Identifier: MIT

package recurring

import (
	"reflect"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// keepHistory writes down what bills were until this command, for the budgets of months that are over. It looks at what
// became of a bill and not at what somebody did, so it misses no way to change one: a cancellation is a record of its own
// that knows a bill by its name, and another name ends it. Skip asks it too, which leaves the bill as it is.
func keepHistory(tx *kernel.Tx) error { return keepHistoryOf(tx, "") }

// keepHistoryOf is keepHistory, and looks at the bill with an id also when it did not change.
func keepHistoryOf(tx *kernel.Tx, id string) error {
	deltas, err := kernel.Deltas(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	cancelled, before, err := cancellations(tx)
	if err != nil {
		return err
	}
	was := map[string]*domain.Recurring{}
	for _, d := range deltas {
		was[d.ID] = d.Before
	}
	items, err := kernel.List(tx, kernel.Recurring)
	if err != nil {
		return err
	}
	for _, item := range items {
		old, changed := was[item.ID]
		if !changed {
			old = &item
		}
		if old == nil {
			old = &domain.Recurring{}
		}
		then, now := marked(*old, before), marked(item, cancelled)
		if !changed && item.ID != id && then.CancelledOn.Equal(now.CancelledOn) {
			continue
		}
		if err := keepVersion(tx, then, now); err != nil {
			return err
		}
	}
	return nil
}

func marked(item domain.Recurring, cancelled []domain.SubscriptionCancellation) domain.Recurring {
	return cancelwatch.Mark([]domain.Recurring{item}, cancelled)[0]
}

// cancellations returns what is cancelled now, and what was before this command.
func cancellations(tx *kernel.Tx) (now, before []domain.SubscriptionCancellation, err error) {
	if now, err = kernel.List(tx, kernel.Cancellations); err != nil {
		return nil, nil, err
	}
	deltas, err := kernel.Deltas(tx, kernel.Cancellations)
	if err != nil || len(deltas) == 0 {
		return now, now, err
	}
	before = slices.Clone(now)
	for _, d := range deltas {
		before = slices.DeleteFunc(before, func(c domain.SubscriptionCancellation) bool { return c.ID == d.ID })
		if d.Before != nil {
			before = append(before, *d.Before)
		}
	}
	return now, before, nil
}

func keepVersion(tx *kernel.Tx, before, after domain.Recurring) error {
	if before.ID == "" && after.CreatedAt.IsZero() {
		return nil // it is an old one that nobody saw being added, so the history begins with its first change
	}
	if !before.RemovedOn.IsZero() && !after.RemovedOn.IsZero() && before.CancelledOn.Equal(after.CancelledOn) || !before.EverSpread() && !after.EverSpread() && !turned(before, after) {
		return nil
	}
	if !after.RemovedOn.IsZero() {
		after.AccountID = before.AccountID // its account can go together with it, and that is no other account
	}
	if _, exists, err := kernel.Get(tx, kernel.Categories, before.CategoryID); err != nil {
		return err
	} else if !exists && before.CategoryID != "" {
		before.CategoryID = after.CategoryID // it became a part of that one, with all that was ever filed there
	}
	dealt := dealings{tx: tx, id: after.ID}
	kept, err := after.KeepHistory(before, tx.Today(), dealt.became)
	if err != nil {
		return err
	}
	stored, _, err := kernel.Get(tx, kernel.Recurring, after.ID)
	if err != nil {
		return err
	}
	if reflect.DeepEqual(stored.History, kept.History) && stored.FirstDue.Equal(kept.FirstDue) {
		return nil
	}
	stored.History, stored.FirstDue = kept.History, kept.FirstDue
	return kernel.Put(tx, kernel.Recurring, stored)
}

// turned reports whether a bill that nobody puts money aside for became one that its history has to tell of. A cancellation
// or a removal has its own day, so the history gets it only once it is taken back.
func turned(before, after domain.Recurring) bool {
	return before.CategoryID != after.CategoryID || before.AccountID != after.AccountID || before.Paused != after.Paused ||
		!before.Active() && after.Active()
}

// dealings knows what became of the due days of a bill that comes less often than every month. Its payment is one that was
// matched or booked, also when it pays a debt: only a bill of every month stands for the payment of one (bills.Payers).
type dealings struct {
	tx    *kernel.Tx
	id    string
	known *dates // read when somebody asks
}

func (d *dealings) became(due time.Time) (domain.Dealing, error) {
	if d.known == nil {
		known, err := readDates(d.tx)
		if err != nil {
			return domain.DueOpen, err
		}
		d.known = &known
	}
	id := bills.RecurringBill(d.id)
	if at, ok := d.known.Marked[domain.OccurrenceKey(id, due)]; ok && bills.Skipped(at) {
		return domain.DueSkipped, nil
	}
	if done, err := d.known.Settled(id, due); err != nil || done {
		return domain.DuePaid, err
	}
	return domain.DueOpen, nil
}
