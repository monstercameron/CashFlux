// SPDX-License-Identifier: MIT

package holdings

import (
	"cmp"
	"math/big"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// Order says which shares a sale uses first.
type Order string

// The orders. Their values are what a stored sale has as its method.
const (
	OldestFirst  Order = "fifo"
	DearestFirst Order = "hifo"
	NewestFirst  Order = "lifo"
)

// Term says how long shares were held.
type Term string

const (
	// Long is more than a year.
	Long Term = "long"
	// Short is a year or less.
	Short Term = "short"
	// Undated means that nobody knows when they were bought.
	Undated Term = "undated"
)

// Used is the part of a purchase that a sale took. LeftShares and LeftCost are what stayed of it.
type Used struct {
	Purchase
	Proceeds   int64
	Gain       int64
	Term       Term
	LeftShares quantity.Decimal
	LeftCost   int64
}

// Sale is what selling brought. The parts add up: Used to the shares sold, Cost and Gain, and Long,
// Short and Undated to Gain. What it cost and Left together are what the shares cost before.
//
// Known is false when nobody has said what some of the shares cost. Then the cost and the gains of the
// sale say nothing.
type Sale struct {
	Used                 []Used
	Known                bool
	Cost, Gain           int64
	Long, Short, Undated int64
	Left                 Position
}

// Available returns how many shares had been bought by a day. Shares without a day count.
func (p Position) Available(day time.Time) quantity.Decimal {
	available := p.Undated.Shares
	for _, purchase := range p.Purchases {
		if !purchase.Day.After(day) {
			available += purchase.Shares // no more than Bought, which fits
		}
	}
	return available
}

// Sell takes shares out of the purchases that had been made by a day.
//
// Part of a purchase takes its cost along in proportion, rounded once, and leaves the rest of it
// there, so that no cent of the cost is lost however often the holding is sold from. What was
// received is divided over the shares and adds up to the whole.
func (p Position) Sell(shares quantity.Decimal, received int64, day time.Time, order Order) (Sale, error) {
	switch {
	case shares <= 0 || received < 0:
		return Sale{}, ErrNothing
	case p.Differ:
		return Sale{}, ErrDiffer
	case shares > p.Available(day):
		return Sale{}, ErrTooMany
	}
	from := slices.Clone(p.Purchases)
	if p.Undated.Shares > 0 {
		from = append([]Purchase{p.Undated}, from...)
	}
	slices.SortStableFunc(from, order.compare)

	sale := Sale{Left: p, Known: true}
	sale.Left.Purchases, sale.Left.Undated = nil, Purchase{}
	open := shares
	for _, purchase := range from {
		take := min(open, purchase.Shares)
		if purchase.Day.After(day) {
			take = 0
		}
		used, left, err := purchase.split(take)
		if err != nil {
			return Sale{}, err
		}
		if take > 0 {
			open -= take
			sale.Known = sale.Known && purchase.Known
			sale.Used = append(sale.Used, Used{Purchase: used, Term: termOf(used.Day, day), LeftShares: left.Shares, LeftCost: left.Cost})
		}
		if left.Shares > 0 {
			if left.Dated() {
				sale.Left.Purchases = append(sale.Left.Purchases, left)
			} else {
				sale.Left.Undated = left
			}
		}
	}
	slices.SortFunc(sale.Left.Purchases, oldest)
	if err := sale.settle(received); err != nil {
		return Sale{}, err
	}
	return sale, sale.leave(p, shares)
}

// split divides a purchase into the shares taken and those left, with their cost.
func (p Purchase) split(take quantity.Decimal) (used, left Purchase, err error) {
	used, left = p, p
	used.Shares, left.Shares = take, p.Shares-take
	if used.Cost, err = money.MulDiv(p.Cost, int64(take), int64(p.Shares), money.RoundHalfAwayFromZero); err != nil {
		return used, left, err
	}
	left.Cost, err = money.Sub(p.Cost, used.Cost)
	return used, left, err
}

// settle divides what was received over the shares that were used and adds up the gain.
func (s *Sale) settle(received int64) error {
	weights := make([]int64, len(s.Used))
	for i, used := range s.Used {
		weights[i] = int64(used.Shares)
	}
	parts, err := money.Allocate(received, weights)
	if err != nil {
		return err
	}
	for i := range s.Used {
		used := &s.Used[i]
		used.Proceeds = parts[i]
		if used.Gain, err = money.Sub(used.Proceeds, used.Cost); err != nil {
			return err
		}
		kind := map[Term]*int64{Long: &s.Long, Short: &s.Short, Undated: &s.Undated}[used.Term]
		for _, sum := range []struct {
			to  *int64
			add int64
		}{{&s.Cost, used.Cost}, {&s.Gain, used.Gain}, {kind, used.Gain}} {
			if *sum.to, err = money.Add(*sum.to, sum.add); err != nil {
				return err
			}
		}
	}
	return nil
}

// leave works out what the position has after the sale.
func (s *Sale) leave(before Position, shares quantity.Decimal) error {
	s.Left.Shares = before.Shares - shares
	s.Left.Bought = 0
	for _, purchase := range s.Left.Purchases {
		s.Left.Bought += purchase.Shares
	}
	if before.Cost == nil {
		return s.Left.addUp() // the shares nobody knew the cost of may be gone
	}
	cost, err := money.Sub(*before.Cost, s.Cost)
	s.Left.Cost = &cost
	return err
}

// CanTakeBack reports whether the purchases a sale used are still as it left them.
func (p Position) CanTakeBack(used []Used) bool {
	for _, part := range used {
		now := p.Undated
		if part.Dated() {
			now = Purchase{}
			if i := slices.IndexFunc(p.Purchases, func(have Purchase) bool { return have.ID == part.ID }); i >= 0 {
				now = p.Purchases[i]
			}
			if now.Shares > 0 && !now.Day.Equal(part.Day) {
				return false
			}
		}
		if now.Shares != part.LeftShares || now.Shares > 0 && (now.Cost != part.LeftCost || now.Known != part.Known) {
			return false
		}
	}
	return len(used) > 0
}

// TakeBack puts the parts of purchases that a sale had used back where they came from. Taking back
// the last sale leaves exactly what there was before it.
func (p Position) TakeBack(used []Used) (Position, error) {
	p.Purchases = slices.Clone(p.Purchases)
	for _, part := range used {
		if part.Shares <= 0 {
			return p, ErrNothing
		}
		var err error
		if p.Shares, err = p.Shares.Add(part.Shares); err != nil {
			return p, err
		}
		if !part.Known {
			p.Cost = nil
		}
		if p.Cost != nil {
			cost, err := money.Add(*p.Cost, part.Cost)
			if err != nil {
				return p, err
			}
			p.Cost = &cost
		}
		if err = p.putBack(part.Purchase); err != nil {
			return p, err
		}
	}
	slices.SortFunc(p.Purchases, oldest)
	return p, nil
}

func (p *Position) putBack(part Purchase) error {
	to := &p.Undated
	if part.Dated() {
		i := slices.IndexFunc(p.Purchases, func(have Purchase) bool { return have.ID == part.ID })
		if i < 0 {
			p.Purchases = append(p.Purchases, Purchase{ID: part.ID, Day: part.Day, Known: part.Known, Note: part.Note})
			i = len(p.Purchases) - 1
		}
		to = &p.Purchases[i]
		p.Bought += part.Shares // no more than Shares, which fits
	} else if to.Shares == 0 {
		to.Known = part.Known
	}
	to.Shares += part.Shares
	if !to.Known {
		return nil
	}
	var err error
	to.Cost, err = money.Add(to.Cost, part.Cost)
	return err
}

// compare puts the purchase that is used first at the front.
func (o Order) compare(a, b Purchase) int {
	switch o {
	case NewestFirst:
		return cmp.Or(b.Day.Compare(a.Day), cmp.Compare(a.ID, b.ID))
	case DearestFirst:
		return cmp.Or(dearer(b, a), oldest(a, b))
	default:
		return oldest(a, b)
	}
}

// dearer compares what one share cost, exactly. A cost nobody knows is below all others.
func dearer(a, b Purchase) int {
	if a.Known != b.Known {
		if a.Known {
			return 1
		}
		return -1
	}
	return product(a.Cost, b.Shares).Cmp(product(b.Cost, a.Shares))
}

func product(cost int64, shares quantity.Decimal) *big.Int {
	return new(big.Int).Mul(big.NewInt(cost), big.NewInt(int64(shares)))
}

// termOf says how long shares were held that were bought and sold on these days.
func termOf(bought, sold time.Time) Term {
	switch {
	case bought.IsZero():
		return Undated
	case HeldLong(bought, sold):
		return Long
	default:
		return Short
	}
}

// HeldLong reports whether shares bought on one day have been held for more than a year on another,
// which is after the same day of the next year. IRS Publication 550 counts from the day after the
// trade, so that day itself is still "a year or less". What was bought on the last day of February is
// held for more than a year from March 1, also when a February 29 lies in between: Revenue Ruling 66-7
// counts from the last day of a month to the first day of another. A zero date is never long-term.
func HeldLong(bought, on time.Time) bool {
	if bought.IsZero() || on.IsZero() {
		return false
	}
	next := dayOf(bought).AddDate(0, 0, 1) // the first day that counts
	return !dayOf(on).Before(next.AddDate(1, 0, 0))
}

// Lots returns the used parts as a stored sale keeps them.
func (s Sale) Lots() []domain.SoldLot {
	var lots []domain.SoldLot
	for _, u := range s.Used {
		lots = append(lots, domain.SoldLot{
			LotID: u.ID, Date: u.Day, Shares: u.Shares, BasisMinor: u.Cost, ProceedsMinor: u.Proceeds, Note: u.Note,
			CostUnknown: !u.Known, LeftShares: u.LeftShares, LeftMinor: u.LeftCost,
		})
	}
	return lots
}

// UsedIn returns the parts a stored sale used, and how long they had been held on its day.
func UsedIn(sale domain.RealizedSale) []Used {
	var used []Used
	for _, lot := range sale.Used {
		day := dayOf(lot.Date)
		used = append(used, Used{
			Purchase: Purchase{ID: lot.LotID, Day: day, Shares: lot.Shares, Cost: lot.BasisMinor, Known: !lot.CostUnknown, Note: lot.Note},
			Proceeds: lot.ProceedsMinor, Gain: lot.ProceedsMinor - lot.BasisMinor, Term: termOf(day, dayOf(sale.Date)),
			LeftShares: lot.LeftShares, LeftCost: lot.LeftMinor,
		})
	}
	return used
}
