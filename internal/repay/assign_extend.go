// SPDX-License-Identifier: MIT

package repay

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
)

// assignStepHook is set by tests to count inner older-month inspections in assigning.
var assignStepHook func()

// doneOlder reports whether an earlier month (strictly before last-1) can never accept money from
// any payment on or after curDay.
func (a *assigning) doneOlder(s shared, after month, curDay time.Time) bool {
	least := a.p.least(s.month.due)
	for k, ask := range s.month.asks {
		if ask.marked && !ask.on.IsZero() && !ask.on.Before(after.first()) && !curDay.After(ask.on) {
			return false
		}
		if ask.kept && !ask.itself {
			part := s.got.parts[k]
			if ask.upTo.Amount == 0 {
				if part.own == 0 {
					return false
				}
			} else if part.in(ask.upTo.Currency) < ask.upTo.Amount || part.own < least {
				return false
			}
		}
	}
	return true
}

func cloneMonthShare(in *monthShare) *monthShare {
	if in == nil {
		return nil
	}
	out := *in
	out.pieces = slices.Clone(in.pieces)
	out.parts = slices.Clone(in.parts)
	for i := range out.parts {
		out.parts[i].pieces = slices.Clone(in.parts[i].pieces)
	}
	return &out
}

// cloneActive returns a copy of a that can safely extend with one later payment without mutating a.
// Only months from a.oldest onward (and any month after a.at already in a.got) can be touched by a
// later payment, so earlier historical monthShare entries are shared read-only.
func (a *assigning) cloneActive(p *Payments) *assigning {
	out := &assigning{
		p:       p,
		got:     maps.Clone(a.got),
		passed:  maps.Clone(a.passed),
		open:    maps.Clone(a.open),
		months:  slices.Clone(a.months),
		known:   slices.Clone(a.known),
		at:      a.at,
		oldest:  a.oldest,
		over:    a.over,
		lastDay: a.lastDay,
	}
	for i := out.oldest; i < len(out.known); i++ {
		cp := cloneMonthShare(out.known[i].got)
		out.known[i].got = cp
		out.got[out.known[i].month.due] = cp
	}
	for i := len(out.known); i < len(out.months); i++ {
		due := out.months[i]
		if existing, ok := out.got[due]; ok {
			out.got[due] = cloneMonthShare(existing)
		}
	}
	if len(out.months) > 0 {
		lastMonth := out.months[len(out.months)-1]
		for due, existing := range out.got {
			if due.After(lastMonth) {
				out.got[due] = cloneMonthShare(existing)
			}
		}
	}
	return out
}

// extend assigns one additional payment strictly after a.lastDay (with a.p.known == false and
// non-named) in O(1) active months instead of replaying the full loan history. It returns the due
// dates whose pieces received x.
func (a *assigning) extend(x piece) ([]time.Time, error) {
	if len(a.months) == 0 {
		return nil, nil
	}
	startOldest := a.oldest
	day := dayOf(a.p.account)
	end := a.p.next(bills.NextDue(day, x.day))
	for last := a.months[len(a.months)-1]; last.Before(end); last = a.p.next(last) {
		a.months = append(a.months, a.p.next(last))
	}
	beforeLen := make(map[time.Time]int, len(a.months)-startOldest)
	for i := startOldest; i < len(a.months); i++ {
		if g := a.got[a.months[i]]; g != nil {
			beforeLen[a.months[i]] = len(g.pieces)
		}
	}
	if err := a.assignOne(x); err != nil {
		return nil, err
	}
	var touched []time.Time
	for i := startOldest; i < len(a.months); i++ {
		due := a.months[i]
		if g := a.got[due]; g != nil && len(g.pieces) > beforeLen[due] {
			touched = append(touched, due)
		}
	}
	return touched, nil
}
