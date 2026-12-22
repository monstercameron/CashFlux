// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

func (s service) Move(ctx context.Context, itemID string, due, to time.Time) (kernel.Receipt, error) {
	return s.do(ctx, "move", func(tx *kernel.Tx) error {
		item, err := scheduled(tx, itemID)
		if err != nil {
			return err
		}
		book, err := dues.Read(tx, tx.Now())
		if err != nil {
			return err
		}
		b := records{Book: book, now: tx.Now()}
		due, to = item.ScheduledOn(dateutil.CalendarDayUTC(due)), dateutil.CalendarDayUTC(to)
		if err := (dates{b.DueDates}).open(item, due); err != nil {
			return err
		}
		next, err := b.atNext(item)
		if err != nil {
			return err
		}
		if !due.Equal(next.NextDue) {
			return problem("due", ProblemNotNext, item.Label, next.DayOf(next.NextDue))
		}
		switch days := b.window(next); {
		case days == nil:
			return problem("to", ProblemCannotMove, item.Label)
		case to.Before(days.From) || to.After(days.To):
			return problem("to", ProblemMoveDay, item.Label, days.From, days.To)
		}
		return kernel.Put(tx, kernel.Recurring, item.Move(due, to))
	})
}

// movable says where the next payment of an item can go.
func (b records) movable(id string) (*Movable, error) {
	item, ok := b.Item(id)
	if !ok || item.Paused || item.NextDue.IsZero() {
		return nil, nil
	}
	next, err := b.atNext(item)
	if err != nil || next.Ended(next.NextDue) {
		return nil, err
	}
	return b.window(next), nil
}

// window returns the days between the payments before and after the next one of an item, from today on.
// Within them a payment never changes places with another one, so its day always names it.
func (b records) window(item domain.Recurring) *Movable {
	out := Movable{Due: item.DayOf(item.NextDue), From: item.DueBefore(item.NextDue).AddDate(0, 0, 1), To: item.DueAfter(item.NextDue).AddDate(0, 0, -1)}
	if out.From.Before(b.Today) {
		out.From = b.Today
	}
	if out.To.Before(out.From) {
		return nil
	}
	return &out
}
