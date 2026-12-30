// SPDX-License-Identifier: MIT

package repay

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// extendDuePlan incrementally extends beforePlan with a single newly added payment dated strictly
// after beforePlan's latest payment, avoiding a full replay of Payments.allocate.
func (b *Book) extendDuePlan(beforePlan *duePlan, added domain.Transaction) (*duePlan, bool, error) {
	named, ok := b.canExtendDuePlan(beforePlan, added)
	if !ok {
		return nil, false, nil
	}
	snap := beforePlan.allocSnap
	names := snap.p.names
	if named != nil {
		names = maps.Clone(names)
		if names == nil {
			names = map[string]bookedFor{}
		}
		names[added.ID] = *named
	}
	pDay := dateutil.CalendarDayUTC(added.Date)
	stated := b.Stated(added)
	addedMove := move{id: added.ID, day: pDay, in: stated, pay: stated}
	moves := make([]move, len(snap.p.moves)+1)
	copy(moves, snap.p.moves)
	moves[len(snap.p.moves)] = addedMove
	extP := &Payments{
		account:    b.Account,
		confirmed:  b.confirmations,
		first:      snap.p.first,
		listedFrom: snap.p.listedFrom,
		names:      names,
		moves:      moves,
	}
	if b.home != nil {
		h := *b.home
		if h.cache == nil {
			h = h.Remembering()
		}
		mc := h.cache.monthsCache
		paying := mc.payingOf(h, b.Account)
		extP.read = func(due time.Time) (month, error) { return mc.monthOf(h, b.Account, due, paying) }
		extP.worthOf = h.worthOf(b.Account, b.Rows)
	}
	ext := snap.cloneActive(extP)
	x := piece{move: addedMove, own: stated}
	var touched []time.Time
	var err error
	if named != nil {
		due := ofDebt(b.Account, named.named)
		if err = ext.toNamed(x); err != nil {
			return nil, false, err
		}
		if pDay.After(ext.lastDay) {
			ext.lastDay = pDay
		}
		touched = []time.Time{due}
	} else if touched, err = ext.extend(x); err != nil {
		return nil, false, err
	}
	rowByID := maps.Clone(beforePlan.rowByID)
	addedIdx := len(b.Rows) - 1
	if addedIdx < 0 || b.Rows[addedIdx].ID != added.ID {
		addedIdx = b.Find(added.ID)
	}
	rowByID[added.ID] = addedIdx
	anchors := b.extendAnchors(beforePlan.anchors, ext, touched, added)
	interestIDs := slices.Clone(beforePlan.interestIDs)
	extra := b.claimInterestIndexed(anchors, interestIDs, rowByID)
	b.promotePostConfirmAnchors(anchors, rowByID)
	out := &duePlan{
		book:          b,
		anchors:       anchors,
		rowByID:       rowByID,
		interestIDs:   interestIDs,
		lenderByMonth: beforePlan.lenderByMonth,
		allocSnap:     ext,
		extra:         extra,
	}
	out.startLedger()
	return out, true, nil
}

func (b *Book) canExtendDuePlan(beforePlan *duePlan, added domain.Transaction) (*bookedFor, bool) {
	if beforePlan == nil || beforePlan.allocSnap == nil || len(beforePlan.anchors) == 0 {
		return nil, false
	}
	before := beforePlan.book
	if len(b.Rows) != len(before.Rows)+1 ||
		strings.HasPrefix(added.ID, InterestPrefix+b.Account.ID+"-") ||
		!sameDebtTerms(&b.Account, &before.Account) ||
		!slices.EqualFunc(b.confirmations, before.confirmations, time.Time.Equal) {
		return nil, false
	}
	pDay := dateutil.CalendarDayUTC(added.Date)
	snap := beforePlan.allocSnap
	if pDay.Before(snap.p.first) || !pDay.After(snap.lastDay) {
		return nil, false
	}
	// If any earlier due date was marked paid on pDay (without a payment on pDay yet), adding a
	// payment on pDay flips paidOnDay from false to true and can retroactively reassign earlier payments.
	for i := range snap.known {
		for _, ask := range snap.known[i].month.asks {
			if ask.marked && ask.on.Equal(pDay) {
				return nil, false
			}
		}
	}
	sameHome := (b.home == nil && before.home == nil) ||
		(b.home != nil && before.home != nil && b.home.cache != nil && before.home.cache != nil && b.home.cache.monthsCache == before.home.cache.monthsCache)
	if sameHome {
		if _, isNamed := snap.p.names[added.ID]; isNamed {
			return nil, false
		}
		return nil, true
	}
	// Future recurring bill payment in OnTheirDays: h.after(way) only changed Dealt for way's due
	// date, and bookedDues names added for that due date. Safe to extend with toNamed when that due
	// date is strictly after every month already visited by prior payments.
	if b.home == nil || before.home == nil || len(b.home.tried) != len(before.home.tried)+1 {
		return nil, false
	}
	way := b.home.tried[len(b.home.tried)-1]
	if !way.itself || way.last {
		return nil, false
	}
	if _, repeats := bills.RecurringIDFromAccount(way.bill.AccountID); !repeats {
		return nil, false
	}
	if added.ID != way.id(0) {
		return nil, false
	}
	namedDay := dateutil.CalendarDayUTC(way.bill.Named())
	due := ofDebt(b.Account, namedDay)
	if len(snap.months) == 0 || !due.After(snap.months[snap.at]) {
		return nil, false
	}
	if g := snap.got[due]; g != nil && g.own > 0 {
		return nil, false
	}
	return &bookedFor{bill: way.bill.AccountID, named: namedDay}, true
}

func (b *Book) extendAnchors(prev []interestAnchor, ext *assigning, touched []time.Time, added domain.Transaction) []interestAnchor {
	anchors := make([]interestAnchor, len(prev))
	for i, a := range prev {
		a.entry = ""
		if len(a.from) > 0 {
			a.payment = a.from[0]
		}
		anchors[i] = a
	}
	slices.SortFunc(touched, time.Time.Compare)
	addedAnchorIdx := -1
	for _, due := range touched {
		target := due
		if ext.passed[added.ID].Equal(due) {
			target = previous(b.Account.DueDayOfMonth, due)
		}
		firstID := b.earliestPieceForTarget(ext, target, added.ID)
		if firstID != added.ID {
			if idx := slices.IndexFunc(anchors, func(a interestAnchor) bool {
				return len(a.from) > 0 && a.from[0].ID == firstID
			}); idx >= 0 {
				if !slices.ContainsFunc(anchors[idx].from, func(r domain.Transaction) bool { return r.ID == added.ID }) {
					anchors[idx].from = append(slices.Clone(anchors[idx].from), added)
				}
				continue
			}
		}
		if addedAnchorIdx >= 0 {
			anchors[addedAnchorIdx].due, anchors[addedAnchorIdx].key = target, MonthOf(target)
			continue
		}
		addedAnchorIdx = len(anchors)
		anchors = append(anchors, interestAnchor{
			firstDue: target, due: target, key: MonthOf(target),
			payment: added, from: []domain.Transaction{added},
		})
	}
	slices.SortFunc(anchors, compareAnchors)
	return anchors
}

// earliestPieceForTarget finds the earliest payment ID mapped to target in ext (either directly in
// ext.got[target] or passed from target's window into next(target)).
func (b *Book) earliestPieceForTarget(ext *assigning, target time.Time, fallbackID string) string {
	var best piece
	found := false
	consider := func(x piece) {
		if !found || x.day.Before(best.day) || (x.day.Equal(best.day) && (x.pay > best.pay || x.pay == best.pay && x.id < best.id)) {
			best, found = x, true
		}
	}
	if g := ext.got[target]; g != nil {
		for _, x := range g.pieces {
			if !ext.passed[x.id].Equal(target) {
				consider(x)
			}
		}
	}
	nextDue := bills.NextDue(b.Account.DueDayOfMonth, target.AddDate(0, 0, 1))
	if g := ext.got[nextDue]; g != nil {
		for _, x := range g.pieces {
			if ext.passed[x.id].Equal(nextDue) {
				consider(x)
			}
		}
	}
	if !found {
		return fallbackID
	}
	return best.id
}
