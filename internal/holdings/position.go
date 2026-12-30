// SPDX-License-Identifier: MIT

// Package holdings works out what the shares, funds and coins in an account are worth, what they
// cost, and what selling them brought. All amounts are whole minor units in the currency of the
// account, numbers of shares and prices are exact, and each figure is rounded once. What nobody has
// entered is unknown, which is never the same as zero.
//
// formal/lean/CashFlux/Investments.lean proves the arithmetic and writes the numbers the tests compare
// with.
package holdings

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

var (
	// ErrDiffer means that the purchases of a holding add up to more shares or a higher cost than
	// the holding has. Somebody has to say which is right.
	ErrDiffer = errors.New("holdings: the purchases are more than the holding")
	// ErrTooMany means that a sale is about more shares than had been bought by its day.
	ErrTooMany = errors.New("holdings: more shares than were bought by then")
	// ErrNothing means that a sale or a purchase is not about any shares, or an amount is negative.
	ErrNothing = errors.New("holdings: the number of shares or the amount is not usable")
)

// Purchase is a number of shares bought on one day.
type Purchase struct {
	ID string
	// Day is zero for shares nobody has given a day for. They count as the oldest.
	Day    time.Time
	Shares quantity.Decimal
	// Cost is what all of them cost. Known is false when nobody has said.
	Cost  int64
	Known bool
	Note  string
}

// Dated reports whether the day of the purchase is known.
func (p Purchase) Dated() bool { return !p.Day.IsZero() }

// Position is a holding with exact numbers.
type Position struct {
	Currency string
	// Units are what the household counts its amounts in.
	Units  currency.Units
	Shares quantity.Decimal
	// Cost is what the shares cost in all, nil when nobody has said for all of them.
	Cost *int64
	// Price is the price of one share, nil when there is none.
	Price *quantity.Decimal
	// Fee is what the fund takes each year in percent, nil when nobody has entered it.
	Fee *quantity.Decimal
	// Purchases are the dated ones, oldest first.
	Purchases []Purchase
	// Undated are the shares that no dated purchase explains. It has none when the purchases explain
	// them all.
	Undated Purchase
	// Bought is what the dated purchases add up to. Differ says that this is more than there is, in
	// shares or in cost, so that nothing can be worked out from the purchases.
	Bought quantity.Decimal
	Differ bool
}

// Decimals is how many decimals the household counts the currency in.
func (p Position) Decimals() int { return p.Units.Decimals(p.Currency) }

// Currency returns the currency of a stored holding or sale, and false when nobody can know it.
// Before #625 the forms showed the household's currency whatever the account used, and stored none. In
// an account of the household's currency that is the same. In any other somebody has to say what was
// meant. entered is what is stored of the household's currency from then, and household the one it began
// with: a new one says nothing about what was entered before.
func Currency(stored, entered, account, household string) (string, bool) {
	if stored != "" {
		return stored, true
	}
	return account, account == cmp.Or(entered, household)
}

// Read returns a stored holding in its own currency, or in that of its account when it has none.
func Read(h domain.Holding, code string, units currency.Units) (Position, error) {
	code = cmp.Or(h.Currency, code)
	p := Position{Currency: code, Units: units}
	var err error
	if p.Shares, err = quantity.FromFloat(h.Shares); err != nil {
		return p, fmt.Errorf("holding %s: %w", h.ID, err)
	}
	if p.Price, err = priceOf(h, p.Decimals()); err != nil {
		return p, fmt.Errorf("holding %s: %w", h.ID, err)
	}
	if p.Fee, err = feeOf(h); err != nil {
		return p, fmt.Errorf("holding %s: %w", h.ID, err)
	}
	var spent int64
	for _, lot := range h.Lots {
		shares, err := quantity.FromFloat(lot.Shares)
		if err != nil {
			return p, fmt.Errorf("holding %s: purchase %s: %w", h.ID, lot.ID, err)
		}
		if shares <= 0 {
			continue
		}
		purchase := Purchase{ID: lot.ID, Day: dayOf(lot.Date), Shares: shares, Cost: lot.CostBasisMinor, Known: !lot.CostUnknown || lot.CostBasisMinor != 0, Note: lot.Note}
		p.Purchases = append(p.Purchases, purchase)
		if p.Bought, err = p.Bought.Add(shares); err != nil {
			return p, fmt.Errorf("holding %s: %w", h.ID, err)
		}
		if spent, err = money.Add(spent, purchase.Cost); err != nil {
			return p, fmt.Errorf("holding %s: %w", h.ID, err)
		}
	}
	slices.SortFunc(p.Purchases, oldest)
	return p, p.rest(h, spent)
}

// rest works out what the dated purchases leave over. When they explain every share, the cost is
// theirs, because they are the more exact record of the two.
func (p *Position) rest(h domain.Holding, spent int64) error {
	// While the cost of one purchase is not known, neither is that of the whole or of the rest.
	each := !slices.ContainsFunc(p.Purchases, func(purchase Purchase) bool { return !purchase.Known })
	known := each && (h.CostKnown || h.CostBasisMinor != 0)
	total := h.CostBasisMinor
	if len(p.Purchases) > 0 && p.Bought == p.Shares {
		if each {
			p.Cost = &spent
		}
		return nil
	}
	if known {
		p.Cost = &total
	}
	if p.Bought > p.Shares {
		p.Differ = true
		return nil
	}
	left, err := money.Sub(total, spent)
	if err != nil {
		return fmt.Errorf("holding %s: %w", h.ID, err)
	}
	p.Undated = Purchase{Shares: p.Shares - p.Bought, Cost: left, Known: known}
	if !known {
		p.Undated.Cost = 0
	}
	p.Differ = known && left < 0
	return nil
}

func dayOf(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return dateutil.CalendarDayUTC(t)
}

func oldest(a, b Purchase) int { return cmp.Or(a.Day.Compare(b.Day), cmp.Compare(a.ID, b.ID)) }

// beside returns the exact number beside an older, rounded field. A version that only knows the older
// field may have changed that one. Then the two do not belong together any more, and the older field
// wins, because it was written last.
func beside(number *quantity.Decimal, rounded int64, decimals int) *quantity.Decimal {
	if number == nil {
		return nil
	}
	if same, err := number.Minor(decimals); err != nil || same != rounded {
		return nil
	}
	out := *number
	return &out
}

// priceOf prefers the exact price. A stored price of zero cents alone says nothing, for that is also
// what a price below a cent used to become.
func priceOf(h domain.Holding, decimals int) (*quantity.Decimal, error) {
	if price := beside(h.Price, h.CurrentPriceMinorPerShare, decimals); price != nil {
		return price, nil
	}
	if h.CurrentPriceMinorPerShare == 0 {
		return nil, nil
	}
	price, err := quantity.FromMinor(h.CurrentPriceMinorPerShare, decimals)
	return &price, err
}

func feeOf(h domain.Holding) (*quantity.Decimal, error) {
	if fee := beside(h.YearlyFee, int64(h.ExpenseRatioBps), 2); fee != nil {
		return fee, nil
	}
	if h.ExpenseRatioBps == 0 {
		return nil, nil
	}
	fee, err := quantity.FromMinor(int64(h.ExpenseRatioBps), 2)
	return &fee, err
}

// Value returns what the shares are worth, and false without a price.
func (p Position) Value() (money.Money, bool, error) {
	if p.Price == nil {
		return money.Money{}, false, nil
	}
	value, err := quantity.Value(p.Shares, *p.Price, p.Decimals())
	return money.New(value, p.Currency), err == nil, err
}

// Gain returns what the shares are worth more than they cost, and false while one of the two is not
// known.
func (p Position) Gain() (money.Money, bool, error) {
	value, priced, err := p.Value()
	if err != nil || !priced || p.Cost == nil {
		return money.Money{}, false, err
	}
	gain, err := value.Sub(money.New(*p.Cost, p.Currency))
	return gain, err == nil, err
}

// FeeByYear returns what the fund takes in a year at today's worth, and false while the fee or the
// price is not known. A fee of zero takes nothing at any price.
func (p Position) FeeByYear() (money.Money, bool, error) {
	if p.Fee != nil && *p.Fee == 0 {
		return money.Zero(p.Currency), true, nil
	}
	value, priced, err := p.Value()
	if err != nil || !priced || p.Fee == nil {
		return money.Money{}, false, err
	}
	percent, err := money.NewRate(int64(*p.Fee), 100*int64(quantity.One))
	if err != nil {
		return money.Money{}, false, err
	}
	fee, err := percent.Of(value.Amount, money.RoundHalfAwayFromZero)
	return money.New(fee, p.Currency), err == nil, err
}

// Write puts the shares, the cost, the price and the purchases of a position into a stored holding.
func (p Position) Write(h domain.Holding) (domain.Holding, error) {
	var err error
	h.Currency, h.Entered = p.Currency, ""
	if h.Shares, err = p.Shares.Float(); err != nil {
		return h, err
	}
	h.CostBasisMinor, h.CostKnown = 0, p.Cost != nil
	if p.Cost != nil {
		h.CostBasisMinor = *p.Cost
	}
	h.Price, h.CurrentPriceMinorPerShare = p.Price, 0
	if p.Price != nil {
		if h.CurrentPriceMinorPerShare, err = p.Price.Minor(p.Decimals()); err != nil {
			return h, err
		}
	}
	h.YearlyFee, h.ExpenseRatioBps = p.Fee, 0
	if p.Fee != nil {
		bps, err := p.Fee.Minor(2)
		if err != nil {
			return h, err
		}
		h.ExpenseRatioBps = int(bps)
	}
	h.Lots = nil
	for _, purchase := range p.Purchases {
		shares, err := purchase.Shares.Float()
		if err != nil {
			return h, err
		}
		h.Lots = append(h.Lots, domain.Lot{ID: purchase.ID, Date: purchase.Day, Shares: shares, CostBasisMinor: purchase.Cost, Note: purchase.Note, LotDetails: domain.LotDetails{CostUnknown: !purchase.Known}})
	}
	return h, nil
}
