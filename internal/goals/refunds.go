// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// A refund that is linked to a purchase gives back what the purchase took, to the goal and the account it
// came from, and at most what was taken. What was taken last comes back first: formal/lean/CashFlux/Goals.lean
// proves that the parts add up. When the link or the refund goes, the purchase takes it again. How much a
// refund counts for says txnlinks, as everywhere.

// Refunds are the refund links that a purchase hangs together with, and all transactions they name.
type Refunds struct {
	Transactions []domain.Transaction
	Links        []domain.TxnLink
}

// days returns when refunds of a purchase start to count, in order.
func (r Refunds) days(t *domain.Transaction) []time.Time {
	var out []time.Time
	for _, link := range r.Links {
		if link.Kind != domain.TxnLinkRefundPair || len(link.TxnIDs) != 2 || link.TxnIDs[0] != t.ID {
			continue
		}
		for i := range r.Transactions {
			if r.Transactions[i].ID != link.TxnIDs[1] {
				continue
			}
			day := dateutil.CalendarDayUTC(r.Transactions[i].Date)
			if bought := dateutil.CalendarDayUTC(t.Date); day.Before(bought) {
				day = bought
			}
			out = append(out, day)
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return slices.Compact(out)
}

// of returns how much of what a purchase spends in a category was refunded up to a day.
func (r Refunds) of(t *domain.Transaction, category string, day time.Time) (money.Money, error) {
	whole, err := spent(t, category)
	if err != nil || len(r.Links) == 0 || !whole.IsPositive() {
		return money.Zero(t.Amount.Currency), err
	}
	for _, row := range txnlinks.NetTransactionsAsOf(r.Transactions, r.Links, day) {
		if row.ID != t.ID {
			continue
		}
		left, err := spent(&row, category)
		if err != nil {
			return money.Zero(t.Amount.Currency), err
		}
		if left.Amount < whole.Amount {
			return whole.Sub(left)
		}
	}
	return money.Zero(t.Amount.Currency), nil
}

// refundsChanged returns what is to happen when the refunds of a purchase differ and the purchase does
// not: nothing when they come to the same, now and on every day ahead.
func (s *spender) refundsChanged(change TransactionChange) ([]event, error) {
	t := change.After
	if len(change.RefundsBefore.Links) == 0 && len(change.RefundsAfter.Links) == 0 || len(s.remembering(t.ID)) == 0 {
		return nil, nil
	}
	was, is := change.RefundsBefore.days(change.Before), change.RefundsAfter.days(t)
	look := []time.Time{s.today}
	for _, day := range slices.Concat(was, is) {
		if s.ahead(day) {
			look = append(look, day)
		}
	}
	same := true
	for _, category := range categoriesOf(t) {
		for _, day := range look {
			x, errX := change.RefundsBefore.of(change.Before, category, day)
			y, errY := change.RefundsAfter.of(t, category, day)
			if err := errors.Join(errX, errY); err != nil {
				return nil, fmt.Errorf("transaction %q: %w", t.ID, err)
			}
			same = same && x.Amount == y.Amount
		}
	}
	if same {
		return nil, nil
	}
	day := dateutil.CalendarDayUTC(t.Date)
	for _, at := range slices.Concat(was, is) {
		if !s.ahead(at) && at.After(day) {
			day = at
		}
	}
	if s.ahead(day) {
		return nil, nil // the purchase waits itself, and looks at its refunds when its day comes
	}
	return []event{{day: day, refund: true, by: t, refunds: change.RefundsAfter}}, nil
}

func categoriesOf(t *domain.Transaction) []string {
	if len(t.Splits) == 0 {
		return []string{t.CategoryID}
	}
	var out []string
	for _, line := range t.Splits {
		if !slices.Contains(out, line.CategoryID) {
			out = append(out, line.CategoryID)
		}
	}
	return out
}

// expect notes on which days ahead refunds of a purchase give back to the goals it took from.
func (s *spender) expect(t *domain.Transaction, refunds Refunds) {
	for _, i := range s.remembering(t.ID) {
		g := &s.goals[i]
		had := len(g.Spent)
		kept := slices.DeleteFunc(slices.Clone(g.Spent), func(e domain.GoalSpending) bool { return e.TransactionID == t.ID && e.Refund })
		took := slices.ContainsFunc(kept, func(e domain.GoalSpending) bool {
			return e.TransactionID == t.ID && !e.Pending && e.Amount.IsPositive()
		})
		if took {
			for _, day := range refunds.days(t) {
				if s.ahead(day) {
					kept = append(kept, domain.GoalSpending{TransactionID: t.ID, Day: day, Pending: true, Refund: true})
				}
			}
		}
		if len(kept) == had && !took {
			continue
		}
		if !slices.EqualFunc(kept, g.Spent, sameWait) {
			g.Spent, s.changed[i] = kept, true
		}
	}
}

func sameWait(a, b domain.GoalSpending) bool {
	return a.TransactionID == b.TransactionID && a.Pending == b.Pending && a.Refund == b.Refund && a.Day.Equal(b.Day)
}

// part is one thing a purchase took: entry number at of goal number goal.
type part struct{ goal, at int }

// partsOf returns what a purchase took for a category, the latest first.
func (s *spender) partsOf(t *domain.Transaction, category string) []part {
	var out []part
	for i := range s.goals {
		for at, e := range s.goals[i].Spent {
			if e.TransactionID == t.ID && !e.Pending && e.Amount.IsPositive() && s.paidFor(s.goals[i], e, t) == category {
				out = append(out, part{i, at})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b part) int {
		x, y := s.goals[a.goal].Spent[a.at], s.goals[b.goal].Spent[b.at]
		if x.Fund != y.Fund {
			return y.Fund - x.Fund
		}
		return b.at - a.at
	})
	return out
}

// paidFor returns the category that an entry of a goal paid for. Entries of split purchases from before
// that was kept, and those of a category that became another one, go by the goal.
func (s *spender) paidFor(g domain.Goal, e domain.GoalSpending, t *domain.Transaction) string {
	categories := categoriesOf(t)
	if len(t.Splits) == 0 {
		return categories[0]
	}
	if slices.Contains(categories, e.CategoryID) {
		return e.CategoryID
	}
	return g.CategoryID
}

// refund brings what came back of a purchase to what its refunds are worth on a day.
func (s *spender) refund(next event) error {
	t := next.by
	for _, category := range categoriesOf(t) {
		left, err := next.refunds.of(t, category, next.day)
		if err != nil {
			return fmt.Errorf("transaction %q: %w", t.ID, err)
		}
		for _, p := range s.partsOf(t, category) {
			entry := s.goals[p.goal].Spent[p.at]
			paid, err := s.worth(entry, t)
			if err != nil {
				if !noRate(err) {
					return fmt.Errorf("goal %q: %w", s.goals[p.goal].ID, err)
				}
				s.skip(s.goals[p.goal], t, SkippedNoRate, entry.Amount.Currency)
				continue
			}
			mine := min(left.Amount, paid)
			left.Amount -= mine
			back, err := share(entry.Amount.Amount, mine, paid)
			if err != nil {
				return fmt.Errorf("goal %q: %w", s.goals[p.goal].ID, err)
			}
			switch more := back - (entry.Amount.Amount - entry.Kept().Amount); {
			case more > 0:
				err = s.returns(p, t, money.New(more, entry.Amount.Currency), next.day)
			case more < 0:
				err = s.takeAgain(p, t, category, -more, paid)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func noRate(err error) bool {
	return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
}

// share is the part of an amount that goes with part of a whole.
func share(amount, part, whole int64) (int64, error) {
	if part == whole {
		return amount, nil
	}
	return money.MulDiv(amount, part, whole, money.RoundHalfAwayFromZero)
}

// worth is how much of a purchase an entry paid, in the currency of the purchase. Entries from before
// that was kept go by today's rate.
func (s *spender) worth(e domain.GoalSpending, t *domain.Transaction) (int64, error) {
	switch t.Amount.Currency {
	case e.Paid.Currency:
		return e.Paid.Amount, nil
	case e.Amount.Currency:
		return e.Amount.Amount, nil
	}
	paid, err := s.rates.Convert(e.Amount, t.Amount.Currency)
	return max(paid.Amount, 1), err
}

// returns gives back part of what a purchase took.
func (s *spender) returns(p part, t *domain.Transaction, amount money.Money, day time.Time) error {
	g := &s.goals[p.goal]
	if g.Archived || !g.IsFinancial() {
		return nil // it does not take money any more
	}
	entry := g.Spent[p.at]
	back, err := s.putBack(g, entry.AccountID, amount)
	if noRate(err) {
		s.skip(*g, t, SkippedNoRate, amount.Currency)
		return nil
	}
	if err != nil {
		return fmt.Errorf("goal %q: %w", g.ID, err)
	}
	if !back {
		return nil
	}
	entry.Returned = append(slices.Clone(entry.Returned), domain.GoalReturn{Day: day, Amount: amount})
	g.Spent = slices.Clone(g.Spent)
	g.Spent[p.at] = entry
	*g = g.RecordMove(moveOf(domain.GoalMoveBack, t, entry.AccountID, amount, day))
	s.changed[p.goal] = true
	return nil
}

// takeAgain takes back what refunds gave that count for less now: from where it went, and what is not
// there any more from where the purchase takes its money.
func (s *spender) takeAgain(p part, t *domain.Transaction, category string, amount, paid int64) error {
	g := &s.goals[p.goal]
	entry := g.Spent[p.at]
	code := entry.Amount.Currency
	there := takeFrom(g, entry.AccountID, money.New(amount, code))
	entry.Returned = slices.Clone(entry.Returned)
	day := entry.Returned[len(entry.Returned)-1].Day
	for left, give := amount, there; left > 0 && len(entry.Returned) > 0; {
		last := &entry.Returned[len(entry.Returned)-1]
		now := min(left, last.Amount.Amount)
		if took := min(now, give); took > 0 {
			give -= took
			*g = g.RecordMove(moveOf(domain.GoalMoveSpent, t, entry.AccountID, money.New(took, code), last.Day))
		}
		left -= now
		if last.Amount.Amount -= now; last.Amount.Amount == 0 {
			entry.Returned = entry.Returned[:len(entry.Returned)-1]
		}
	}
	if len(entry.Returned) == 0 {
		entry.Returned = nil
	}
	gone := amount - there
	lost, err := share(paid, gone, entry.Amount.Amount)
	if err != nil {
		return fmt.Errorf("goal %q: %w", g.ID, err)
	}
	entry.Amount.Amount -= gone
	if entry.Paid.Currency != "" {
		entry.Paid.Amount -= lost
	}
	g.Spent = slices.Clone(g.Spent)
	g.Spent[p.at] = entry
	s.changed[p.goal] = true
	if lost == 0 {
		return nil
	}
	_, _, _, err = s.draw(t, category, money.New(lost, t.Amount.Currency), nil, day)
	return err
}

// takeFrom takes up to an amount out of one place of a goal, and returns how much.
func takeFrom(g *domain.Goal, accountID string, amount money.Money) int64 {
	if g.Archived || !g.IsFinancial() {
		return 0
	}
	if accountID == "" {
		if g.CurrentAmount.Currency != amount.Currency {
			return 0
		}
		took := max(min(amount.Amount, g.CurrentAmount.Amount), 0)
		g.CurrentAmount.Amount -= took
		return took
	}
	for i, a := range g.Allocations {
		if a.AccountID != accountID || a.Amount.Currency != amount.Currency {
			continue
		}
		took := max(min(amount.Amount, a.Amount.Amount), 0)
		g.Allocations = slices.Clone(g.Allocations)
		if g.Allocations[i].Amount.Amount -= took; g.Allocations[i].Amount.IsZero() {
			g.Allocations = slices.Delete(g.Allocations, i, i+1)
		}
		return took
	}
	return 0
}
