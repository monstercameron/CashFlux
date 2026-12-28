// SPDX-License-Identifier: MIT

package capgains

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// LossLimit is how much of a net capital loss can be deducted from other income in one year, by
// section 1211(b) of the Internal Revenue Code: $3,000 in cents, and half of it for somebody who is
// married and files a separate return. It is false for a household whose main currency is not the US
// dollar, because the law says it in dollars.
func LossLimit(currency string, separate bool) (int64, bool) {
	switch {
	case currency != "USD":
		return 0, false
	case separate:
		return 150_000, true
	default:
		return 300_000, true
	}
}

// Carried is a loss that goes over from one year into the next, in amounts of zero or more. The
// law keeps shares held for up to a year and those held for longer apart there too.
type Carried struct {
	Short, Long int64
}

// Loss is what becomes of the net loss of a year: Now can be deducted in it, and Later goes over.
// Both are zero without one.
type Loss struct {
	Now   int64
	Later Carried
}

// Settle works out what becomes of the loss of a year into which some of the years before came over,
// by section 1212(b). What is deducted counts there as a short-term gain, so it uses up the short-term
// loss first. formal/lean/CashFlux/Tax.lean proves that nothing of a loss is dropped or counted twice.
//
// The law deducts less when there is too little other income to deduct it from. CashFlux does not know the taxable
// income of a household, so Settle takes it to be enough.
func (s Summary) Settle(before Carried, limit int64) (Loss, error) {
	short, errShort := money.Sub(s.ShortTermMinor, before.Short)
	long, errLong := money.Sub(s.LongTermMinor, before.Long)
	net, errNet := money.Add(short, long)
	if err := errors.Join(errShort, errLong, errNet); err != nil || net >= 0 {
		return Loss{}, err
	}
	out := Loss{Now: limit}
	if net > -limit {
		out.Now = -net
	}
	short, err := money.Add(short, out.Now)
	if err != nil {
		return Loss{}, err
	}
	// A gain of one kind is set against the loss of the other.
	out.Later.Short = max(0, -(short + max(0, long)))
	out.Later.Long = max(0, -(long + max(0, short)))
	return out, nil
}

// Before is what comes over into a year from the years before it.
type Before struct {
	Carried
	// Missing are the currencies of earlier sales without an exchange rate, sorted, and Unknown counts
	// the earlier sales left out as CostUnknown and CurrencyUnclear. With either the loss is not all there is
	// to say.
	Missing []string
	Unknown int
}

// CarriedInto works out what comes over into a year, from the first year with a sale on. A year without
// sales uses up its part of the loss too. limit says how much can be deducted in a year.
func CarriedInto(year int, sales []domain.RealizedSale, books Books, limit func(year int) (int64, error)) (Before, error) {
	byYear, first := map[int][]domain.RealizedSale{}, year
	for _, sale := range sales {
		in := sale.Date.Year()
		byYear[in] = append(byYear[in], sale)
		first = min(first, in)
	}
	var out Before
	missing := map[string]bool{}
	for ; first < year; first++ {
		if out.Carried == (Carried{}) && len(byYear[first]) == 0 {
			continue
		}
		start := time.Date(first, time.January, 1, 0, 0, 0, 0, time.UTC)
		sold, err := Gather(byYear[first], books, start, start.AddDate(1, 0, 0))
		if err != nil {
			return Before{}, err
		}
		most, err := limit(first)
		if err != nil {
			return Before{}, err
		}
		loss, err := sold.Settle(out.Carried, most)
		if err != nil {
			return Before{}, err
		}
		out.Carried = loss.Later
		out.Unknown += sold.NoCost + sold.Unclear
		for _, code := range sold.Missing {
			missing[code] = true
		}
	}
	out.Missing = slices.Sorted(maps.Keys(missing))
	return out, nil
}
