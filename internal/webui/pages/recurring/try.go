// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// oneDue names one due date of a bill.
type oneDue struct{ bill, day string }

func nameOf(due recurring.Due) oneDue {
	return oneDue{due.BillID, due.Day.Format(time.DateOnly)}
}

// plays are the days on which one bill could be paid, with what each does to the cash. The kernel has
// worked out all of them, so the line follows the slider at once.
type plays struct {
	of    oneDue
	moves []recurring.Moved
	// allowed are the days on which the payment may really be put; nil when it cannot be moved.
	allowed *recurring.Movable
	err     error
}

// trial is the payment that is tried on another day. Nothing of it is saved.
type trial struct {
	page *page
	of   rx.Getter[oneDue]
	data *design.Data[plays]
	stop *rx.Signal[float64]
}

func (p *page) tries(ctx context.Context) *trial {
	tr := &trial{page: p, stop: rx.New(0.0)}
	tr.of = func(t *rx.Track) oneDue { return oneDue{p.rc.Query(t, tryKey), p.rc.Query(t, wasKey)} }
	tr.data = design.ReadBy(ctx, tr.of, func(ctx context.Context, of oneDue) (plays, error) {
		day, err := time.Parse(time.DateOnly, of.day)
		if of.bill == "" || err != nil {
			return plays{of: of}, nil
		}
		out := plays{of: of}
		if out.moves, out.err = p.area.Moves(ctx, of.bill, day); out.err == nil {
			// Without them the day can still be tried.
			if detail, err := p.area.Item(ctx, of.bill); err == nil && detail.Movable != nil && detail.Movable.Due.Equal(day) {
				out.allowed = detail.Movable
			}
		}
		return out, nil
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		asked := p.rc.Query(t, onKey)
		_, now, ok := tr.loaded(t)
		if !ok {
			return
		}
		at := slices.IndexFunc(now.moves, func(m recurring.Moved) bool { return m.Day.Format(time.DateOnly) == asked })
		if at < 0 {
			at = tr.planned(t)
		}
		tr.stop.Set(float64(max(at, 0)))
	})
	return tr
}

// tryable are the bills that can be tried on another day: those that take cash, in an amount that is
// known in the household's currency, strictly before any unrated event that stops the forecast line.
func (s sheet) tryable() []recurring.Due {
	if s.Opening.Case == recurring.CaseNoCash {
		return nil
	}
	stop := s.Forecast.StopsAt()
	return slices.DeleteFunc(slices.Clone(s.Forecast.Events), func(due recurring.Due) bool {
		return due.BillID == "" || due.Value == nil || (stop != nil && !due.Day.Before(stop.Day))
	})
}

func (s sheet) canTry(due recurring.Due) bool { return s.tried(nameOf(due)) != nil }

func (s sheet) tried(of oneDue) *recurring.Due {
	all := s.tryable()
	if i := slices.IndexFunc(all, func(due recurring.Due) bool { return nameOf(due) == of }); i >= 0 {
		return &all[i]
	}
	return nil
}

// loaded returns the bill that is tried and all its days, once they are there. A bill that was paid
// meanwhile is not tried any more.
func (tr *trial) loaded(t *rx.Track) (recurring.Due, plays, bool) {
	of := tr.of(t)
	if of.bill == "" {
		return recurring.Due{}, plays{}, false
	}
	now, _ := tr.data.Get(t)
	due := tr.page.now(t).tried(of)
	if due == nil || now.of != of || len(now.moves) == 0 {
		return recurring.Due{}, plays{}, false
	}
	return *due, now, true
}

// planned is the stop at which everything is as it is without trying.
func (tr *trial) planned(t *rx.Track) int {
	due, now, _ := tr.loaded(t)
	day := tr.page.now(t).paidOn(due)
	return slices.IndexFunc(now.moves, func(m recurring.Moved) bool { return m.Day.Equal(day) })
}

// at is the bill and the day the slider stands at.
func (tr *trial) at(t *rx.Track) (due recurring.Due, moved recurring.Moved, ok bool) {
	due, now, ok := tr.loaded(t)
	if i := int(tr.stop.Get(t)); ok && i < len(now.moves) {
		return due, now.moves[i], true
	}
	return due, moved, false
}

// moved is the same while the day is another one than planned.
func (tr *trial) moved(t *rx.Track) (due recurring.Due, moved recurring.Moved, ok bool) {
	due, moved, ok = tr.at(t)
	return due, moved, ok && int(tr.stop.Get(t)) != tr.planned(t)
}

// mayMove reports whether the payment can be put on the day the slider stands at.
func (tr *trial) mayMove(t *rx.Track) bool {
	_, now, _ := tr.loaded(t)
	_, moved, other := tr.moved(t)
	return other && tr.page.now(t).CanEdit && now.allowed != nil && !moved.Day.Before(now.allowed.From) && !moved.Day.After(now.allowed.To)
}

// try shows a bill on the picture with a slider for its day. A drawer that is open closes.
func (p *page) try(due recurring.Due, options ...router.NavOption) {
	of := nameOf(due)
	p.rc.Navigate(p.address(map[string]string{tryKey: of.bill, wasKey: of.day, onKey: ""}, drawerKeys...), options...)
}
