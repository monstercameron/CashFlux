// SPDX-License-Identifier: MIT

package goals

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Two devices that do not hear of each other can both be right and not fit together. A purchase waits for
// its day; on one device somebody corrects it, which changes no goal yet, and on the other one the day comes
// and the goal pays what the purchase cost before. Every entry of a goal therefore remembers what decided
// how much it paid (GoalSpending.Basis). After both met, Mend makes good what differs, as if the correction
// had come last. formal/goals/Meeting.tla has the rule.

// basisOf stands for everything about a purchase that decides what a goal pays of it for a category. It
// names nothing, so that no record is held by it.
func basisOf(t *domain.Transaction, category string) (string, error) {
	amount, err := spent(t, category)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d %s\x00%s\x00%s", amount.Amount, amount.Currency, t.AccountID, t.GoalID))
	return hex.EncodeToString(sum[:6]), nil
}

// BasisWith returns the Basis that an entry of a goal needs once the account of its purchase, and the goal that the
// purchase names, have other ids. t is the purchase with the ids from before. An entry that does not fit its
// purchase stays so, and Mend finds it as before.
func BasisWith(g domain.Goal, e domain.GoalSpending, t *domain.Transaction, accountID, goalID string) (string, error) {
	category := (&spender{}).paidFor(g, e, t)
	basis, err := basisOf(t, category)
	if err != nil || basis != e.Basis {
		return e.Basis, err
	}
	moved := *t
	moved.AccountID, moved.GoalID = accountID, goalID
	return basisOf(&moved, category)
}

// LastDay is the latest day on which something moved the money of the goals, or zero.
func LastDay(all []domain.Goal) time.Time {
	var last time.Time
	for _, g := range all {
		for _, m := range g.Moves {
			if m.Day.After(last) {
				last = m.Day
			}
		}
		for _, e := range g.Spent {
			for _, r := range e.Returned {
				if r.Day.After(last) {
					last = r.Day
				}
			}
		}
	}
	return last
}

// Side is what one of two devices had before their changes were put together.
type Side struct {
	Goals []domain.Goal
	// Transaction finds one, or returns nil.
	Transaction func(id string) *domain.Transaction
}

// gave returns what goals remember of each transaction.
func gave(all []domain.Goal) map[string][]string {
	out := map[string][]string{}
	for _, g := range all {
		for _, e := range g.Spent {
			e.CategoryID = "" // another one after two were merged; samePurchase sees what that means
			out[e.TransactionID] = append(out[e.TransactionID], fmt.Sprintf("%s %+v", g.ID, e))
		}
	}
	for _, entries := range out {
		slices.Sort(entries)
	}
	return out
}

// torn returns the transactions of which the goals have neither what one side had nor what the other had, and
// those that no side had. The goals of a purchase can come from two sides, and then a part is missing or is there twice.
func torn(goals []domain.Goal, transactions []domain.Transaction, sides []Side) []*domain.Transaction {
	has := gave(goals)
	had := make([]map[string][]string, len(sides))
	for i, side := range sides {
		had[i] = gave(side.Goals)
	}
	var out []*domain.Transaction
	for i := range transactions {
		t := &transactions[i]
		remembered := len(has[t.ID]) > 0
		known, whole := false, false
		for at, side := range sides {
			was, entries := side.Transaction(t.ID), had[at][t.ID]
			known, remembered = known || was != nil, remembered || len(entries) > 0
			whole = whole || was != nil && slices.Equal(entries, has[t.ID]) && samePurchase(was, t)
		}
		if !whole && (remembered || !known) {
			out = append(out, t)
		}
	}
	return out
}

// inTurn puts purchases in the order in which goals paid for them: those of the first side, and then those that
// only the other one had. One that was entered after its day is not first because of that day. Those that no side
// paid for come last, by their days.
func inTurn(purchases []*domain.Transaction, sides []Side) {
	at := map[string]int{}
	for _, side := range sides {
		for _, g := range side.Goals {
			for _, e := range g.Spent {
				if _, known := at[e.TransactionID]; !known && !e.Pending {
					at[e.TransactionID] = len(at) + 1
				}
			}
		}
	}
	slices.SortStableFunc(purchases, func(a, b *domain.Transaction) int {
		x, y := cmp.Or(at[a.ID], len(at)+1), cmp.Or(at[b.ID], len(at)+1)
		return cmp.Or(cmp.Compare(x, y), a.Date.Compare(b.Date), cmp.Compare(a.ID, b.ID))
	})
}

func samePurchase(a, b *domain.Transaction) bool {
	categories := append(categoriesOf(a), categoriesOf(b)...)
	return a.Date.Equal(b.Date) && a.GoalID == b.GoalID && a.AccountID == b.AccountID && !slices.ContainsFunc(categories, func(id string) bool {
		x, errX := spent(a, id)
		y, errY := spent(b, id)
		return errX != nil || errY != nil || x != y
	})
}

// Mend makes the goals fit all transactions again after the changes of two devices were put together: a
// purchase that is not what a goal paid for any more is paid anew, what came back becomes what the refunds
// are worth, and a purchase that is dated ahead is waited for. A purchase that is gone is left to Apply, which
// knows what it was. What has fallen due happens first, because the days decide who gets what is there; when
// nothing else is to be done, nothing changes. The goals of f are not changed.
//
// sides are what both devices had. The goals of f can come from either, so a purchase whose part in them is
// not whole gives everything back and is paid anew. A single side is what one device gave that did everything, so
// there only such a purchase changes.
func (f Funds) Mend(transactions []domain.Transaction, booked Booked, sides ...Side) (Spending, error) {
	var again []*domain.Transaction
	if len(sides) > 0 {
		again = torn(f.Goals, transactions, sides)
	}
	s := f.spender()
	for _, t := range again {
		if len(s.remembering(t.ID)) > 0 {
			if _, err := s.giveBack(t); err != nil {
				return Spending{}, err
			}
		}
	}
	returned := s.changed
	f.Goals = s.goals
	settled, err := f.Settle(booked)
	if err != nil {
		return Spending{}, err
	}
	f.Goals = slices.Clone(f.Goals)
	place := make(map[string]int, len(f.Goals))
	for i, g := range f.Goals {
		place[g.ID] = i
	}
	for _, g := range settled.Goals {
		f.Goals[place[g.ID]] = g
	}
	s = f.spender()
	var events []event
	seen := map[string]bool{}
	inTurn(again, sides)
	for _, t := range again {
		seen[t.ID] = true
		_, refunds, err := booked(t.ID)
		if err != nil {
			return Spending{}, err
		}
		if happens := s.eventsOf(t, refunds, nil); s.ahead(happens[0].day) {
			events = append(events, happens...)
		} else if err := s.take(happens[0]); err != nil {
			return Spending{}, err
		} else {
			events = append(events, happens[1:]...)
			if len(happens) == 1 {
				s.expect(t, refunds)
			}
		}
	}
	for _, g := range f.Goals {
		for _, e := range g.Spent {
			if e.Pending || seen[e.TransactionID] || len(sides) == 1 {
				continue
			}
			seen[e.TransactionID] = true
			t, refunds, err := booked(e.TransactionID)
			if err != nil {
				return Spending{}, err
			}
			if t == nil {
				continue
			}
			again, err := s.anew(t, refunds)
			if err != nil {
				return Spending{}, err
			}
			events = append(events, again...)
		}
	}
	for i := range transactions {
		if t := &transactions[i]; s.ahead(dateutil.CalendarDayUTC(t.Date)) && !seen[t.ID] {
			if err := s.await(t); err != nil {
				return Spending{}, err
			}
		}
	}
	mended, err := s.play(events)
	if err != nil || len(mended.Goals) == 0 && len(returned) == 0 {
		return Spending{}, err
	}
	for i, g := range f.Goals { // what was settled or given back, and what stayed so
		if !slices.ContainsFunc(mended.Goals, func(m domain.Goal) bool { return m.ID == g.ID }) &&
			(returned[i] || slices.ContainsFunc(settled.Goals, func(m domain.Goal) bool { return m.ID == g.ID })) {
			mended.Goals = append(mended.Goals, g)
		}
	}
	return mended, nil
}

// anew returns what has to happen again for a purchase that goals paid for.
func (s *spender) anew(t *domain.Transaction, refunds Refunds) ([]event, error) {
	fits, known := true, true
	for _, i := range s.remembering(t.ID) {
		for _, e := range s.goals[i].Spent {
			if e.TransactionID != t.ID || e.Pending {
				continue
			}
			// Entries from before this was kept say neither what they paid for nor, in another currency,
			// how much of it.
			known = known && (e.Basis != "" || e.Amount.Currency == t.Amount.Currency)
			basis, err := basisOf(t, s.paidFor(s.goals[i], e, t))
			if err != nil {
				return nil, fmt.Errorf("transaction %q: %w", t.ID, err)
			}
			fits = fits && cmp.Or(e.Basis, basis) == basis
		}
	}
	if !fits {
		without, err := s.giveBack(t)
		if err != nil {
			return nil, err
		}
		return s.eventsOf(t, refunds, without), nil
	}
	day := dateutil.CalendarDayUTC(t.Date)
	if !known || s.ahead(day) {
		return nil, nil
	}
	for _, at := range refunds.days(t) {
		if !s.ahead(at) && at.After(day) {
			day = at
		}
	}
	return []event{{day: day, refund: true, by: t, refunds: refunds}}, nil
}

// await makes every goal that pays for a purchase dated ahead wait for it.
func (s *spender) await(t *domain.Transaction) error {
	for _, i := range s.fundsFor(t) {
		g := &s.goals[i]
		amount, err := spent(t, g.CategoryID)
		if err != nil {
			return fmt.Errorf("transaction %q: %w", t.ID, err)
		}
		if !amount.IsPositive() || slices.ContainsFunc(g.Spent, func(e domain.GoalSpending) bool { return e.TransactionID == t.ID }) {
			continue
		}
		g.Spent = append(slices.Clone(g.Spent), domain.GoalSpending{TransactionID: t.ID, Day: dateutil.CalendarDayUTC(t.Date), Pending: true})
		s.changed[i] = true
	}
	return nil
}
