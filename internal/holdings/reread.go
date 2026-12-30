// SPDX-License-Identifier: MIT

package holdings

import (
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Reread returns a holding that does not name its currency with its amounts in the currency to. then is the
// currency in whose smallest units they were stored: 100000 stored as dollars is what somebody typed as 1,000.00,
// and that is 1,000 yen and not 100,000. The purchases still add up to what the holding cost.
func Reread(h domain.Holding, then, to string, units currency.Units) (domain.Holding, error) {
	h.Currency, h.Entered = to, ""
	if units.Decimals(then) == units.Decimals(to) {
		return h, nil // every number stays
	}
	price, err := priceOf(h, units.Decimals(then))
	if err != nil {
		return h, fmt.Errorf("holding %s: %w", h.ID, err)
	}
	if h.Price = price; price != nil {
		if h.CurrentPriceMinorPerShare, err = price.Minor(units.Decimals(to)); err != nil {
			return h, fmt.Errorf("holding %s: %w", h.ID, err)
		}
	}
	change := func(minor int64) (int64, error) { return units.Reread(minor, then, to) }
	if h.CostBasisMinor, err = change(h.CostBasisMinor); err != nil {
		return h, fmt.Errorf("holding %s: %w", h.ID, err)
	}
	h.Lots = slices.Clone(h.Lots)
	costs := make([]*int64, len(h.Lots))
	for i := range h.Lots {
		costs[i] = &h.Lots[i].CostBasisMinor
	}
	if err := together(costs, change); err != nil {
		return h, fmt.Errorf("holding %s: purchases: %w", h.ID, err)
	}
	return h, nil
}

// RereadSale does the same for a sale. What it brought less what it cost is still its gain, and the parts still
// add up to it.
func RereadSale(s domain.RealizedSale, then, to string, units currency.Units) (domain.RealizedSale, error) {
	s.Currency, s.Entered = to, ""
	if s.Closed != nil && s.Closed.Currency == "" {
		closed, err := Reread(*s.Closed, then, to, units)
		if err != nil {
			return s, err
		}
		s.Closed = &closed
	}
	if units.Decimals(then) == units.Decimals(to) {
		return s, nil
	}
	change := func(minor int64) (int64, error) { return units.Reread(minor, then, to) }
	short, undated := s.ShortTermGainMinor, s.UndatedGainMinor
	rest := s.GainMinor - s.LongTermGainMinor - short // nothing, unless an older version did not divide the gain
	tied := s.GainMinor == s.ProceedsMinor-s.BasisMinor
	var failed error
	for _, minor := range []*int64{&s.ProceedsMinor, &s.BasisMinor, &s.GainMinor, &s.LongTermGainMinor, &s.ShortTermGainMinor, &s.UndatedGainMinor} {
		if failed == nil {
			*minor, failed = change(*minor)
		}
	}
	if failed != nil {
		return s, fmt.Errorf("sale %s: %w", s.ID, failed)
	}
	if tied {
		s.GainMinor = s.ProceedsMinor - s.BasisMinor
	}
	if rest == 0 { // a part that was all of the gain, or none of it, still is
		if short == 0 {
			s.LongTermGainMinor = s.GainMinor
		}
		s.ShortTermGainMinor = s.GainMinor - s.LongTermGainMinor
		if undated == short {
			s.UndatedGainMinor = s.ShortTermGainMinor
		}
	}
	s.Used = slices.Clone(s.Used)
	costs, brought := make([]*int64, len(s.Used)), make([]*int64, len(s.Used))
	for i := range s.Used {
		costs[i], brought[i] = &s.Used[i].BasisMinor, &s.Used[i].ProceedsMinor
		if s.Used[i].LeftMinor, failed = change(s.Used[i].LeftMinor); failed != nil {
			return s, fmt.Errorf("sale %s: %w", s.ID, failed)
		}
	}
	for _, parts := range [][]*int64{costs, brought} {
		if err := together(parts, change); err != nil {
			return s, fmt.Errorf("sale %s: purchases: %w", s.ID, err)
		}
	}
	return s, nil
}

// together changes parts so that they add up to their changed sum.
func together(parts []*int64, change func(int64) (int64, error)) error {
	weights := make([]int64, len(parts))
	for i, part := range parts {
		weights[i] = *part
	}
	sum, err := money.SumMinor(weights...)
	if err != nil || sum <= 0 || slices.ContainsFunc(weights, func(w int64) bool { return w < 0 }) {
		for _, part := range parts {
			if *part, err = change(*part); err != nil {
				return err
			}
		}
		return nil
	}
	if sum, err = change(sum); err != nil {
		return err
	}
	shares, err := money.Allocate(sum, weights)
	if err != nil {
		return err
	}
	for i, part := range parts {
		*part = shares[i]
	}
	return nil
}
