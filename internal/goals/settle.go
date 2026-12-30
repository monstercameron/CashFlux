// SPDX-License-Identifier: MIT

package goals

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Booked finds a transaction and the refunds linked to it, or nil when it is gone.
type Booked func(id string) (*domain.Transaction, Refunds, error)

// Due reports whether something waited for a day that has come: a purchase that was entered ahead, or a
// refund of one.
func (f Funds) Due() bool {
	if f.Today.IsZero() {
		return false
	}
	s := f.spender()
	return slices.ContainsFunc(f.Goals, func(g domain.Goal) bool { return slices.ContainsFunc(g.Spent, s.due) })
}

func (s *spender) due(e domain.GoalSpending) bool { return e.Pending && !s.ahead(e.Day) }

// Settle lets purchases and refunds that were entered ahead and whose day has come take effect, in the
// order of their days. What a goal holds on a day is always this, so it must run before anybody reads a
// goal or changes one. The goals of f are not changed.
func (f Funds) Settle(booked Booked) (Spending, error) {
	if !f.Due() {
		return Spending{}, nil
	}
	s := f.spender()
	bought, back := map[string]bool{}, map[string][]time.Time{}
	for i := range s.goals {
		g := &s.goals[i]
		if !slices.ContainsFunc(g.Spent, s.due) {
			continue
		}
		var kept []domain.GoalSpending
		for _, e := range g.Spent {
			switch {
			case !s.due(e):
				kept = append(kept, e)
			case e.Refund:
				back[e.TransactionID] = append(back[e.TransactionID], dateutil.CalendarDayUTC(e.Day))
			default:
				bought[e.TransactionID] = true
			}
		}
		g.Spent, s.changed[i] = kept, true
	}
	var events []event
	for id := range bought {
		t, refunds, err := booked(id)
		if err != nil {
			return Spending{}, err
		}
		if t != nil {
			events = append(events, s.eventsOf(t, refunds, nil)...)
		}
	}
	for id, days := range back {
		if bought[id] {
			continue
		}
		t, refunds, err := booked(id)
		if err != nil {
			return Spending{}, err
		}
		if t == nil {
			continue
		}
		slices.SortFunc(days, time.Time.Compare)
		for _, day := range slices.Compact(days) {
			events = append(events, event{day: day, refund: true, by: t, refunds: refunds})
		}
	}
	return s.play(events)
}

// Await makes goals that began or stopped to pay for the purchases of a category wait for those that are
// dated ahead: goals named in f.Categories. What was bought before stays as it is.
func (f Funds) Await(transactions []domain.Transaction) []domain.Goal {
	s := f.spender()
	var out []domain.Goal
	for _, g := range s.goals {
		was, changed := f.Categories[g.ID]
		is := PaysFor(g)
		if !changed || was == is {
			continue
		}
		var kept, added []domain.GoalSpending
		for _, e := range g.Spent {
			if !e.Pending || e.Refund {
				kept = append(kept, e)
			}
		}
		for i := range transactions {
			t := &transactions[i]
			day := dateutil.CalendarDayUTC(t.Date)
			if is == "" || !s.ahead(day) {
				continue
			}
			if amount, err := spent(t, is); err == nil && amount.IsPositive() {
				added = append(added, domain.GoalSpending{TransactionID: t.ID, Day: day, Pending: true})
			}
		}
		slices.SortStableFunc(added, func(a, b domain.GoalSpending) int {
			if byDay := a.Day.Compare(b.Day); byDay != 0 {
				return byDay
			}
			return strings.Compare(a.TransactionID, b.TransactionID)
		})
		after := slices.Concat(kept, added)
		if !slices.EqualFunc(after, g.Spent, sameWait) {
			g.Spent = after
			out = append(out, g)
		}
	}
	return out
}

// PaysFor returns the category whose purchases are paid with the money of a goal, or "".
func PaysFor(g domain.Goal) string {
	if followsSpending(g) {
		return g.CategoryID
	}
	return ""
}

// Follows reports whether a change of transactions can matter to a goal: it pays for purchases, or it names
// a transaction.
func Follows(g domain.Goal) bool {
	return PaysFor(g) != "" || len(g.Spent) > 0 ||
		slices.ContainsFunc(g.Moves, func(m domain.GoalMove) bool { return m.TransactionID != "" }) ||
		slices.ContainsFunc(g.Contributions, func(c domain.GoalContribution) bool { return c.TxnID != "" })
}
