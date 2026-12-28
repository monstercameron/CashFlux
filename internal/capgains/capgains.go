// SPDX-License-Identifier: MIT

// Package capgains adds up what the investments sold in a year brought, for the tax return.
//
// Gains on shares held for more than a year are taxed at other rates than the rest, so the two sums
// stay apart, and the sales stay visible under them so that every sum can be checked.
package capgains

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Books is what a sale needs besides itself.
type Books struct {
	// Rates has the household's currency as its base.
	Rates currency.Rates
	// Accounts are the currencies of the accounts by id.
	Accounts map[string]string
}

// Why says why a sale is not in the sums.
type Why string

const (
	// CostUnknown means that nobody has said what some of the shares cost.
	CostUnknown Why = "costUnknown"
	// CurrencyUnclear means that nobody knows in which currency the sale was entered.
	CurrencyUnclear Why = "currencyUnclear"
	// NoRate means that there is no exchange rate for its currency.
	NoRate Why = "noRate"
)

// Sale is one sale with its amounts in the household's currency.
type Sale struct {
	domain.RealizedSale
	// Left is empty for a sale that is in the sums.
	Left Why
	// Currency is what the amounts are in: the household's currency, or the sale's own when Left is
	// NoRate or CostUnknown.
	Currency string
	// Received is zero when Left is CurrencyUnclear. The others are zero for every sale left out,
	// except with NoRate.
	Received, Cost, Gain, Short, Long money.Money
}

// Summary is what the sales of some days brought. The sums are in the household's currency and only
// of the sales without a Left.
type Summary struct {
	// Sales are all sales in those days, newest first.
	Sales []Sale
	// ShortTermMinor and LongTermMinor are the gains less the losses of shares held for up to a year
	// and for longer. Shares nobody has given a day of purchase for count as short.
	ShortTermMinor, LongTermMinor int64
	// NetMinor is the two together, and ProceedsMinor less BasisMinor.
	NetMinor                  int64
	ProceedsMinor, BasisMinor int64
	// Methods are the ways of choosing which shares were sold, sorted. More than one is allowed, but
	// then the sums do not follow from a single rule.
	Methods []string
	// Missing are the currencies without an exchange rate, sorted.
	Missing []string
	// NoCost and Unclear count the sales left out as CostUnknown and CurrencyUnclear.
	NoCost, Unclear int
}

// LossLimitMinor is how much of a net capital loss can be deducted from other income in one year, by
// section 1211(b) of the Internal Revenue Code: $3,000 in cents, and half of it for somebody who is
// married and files a separate return. It says nothing about amounts in another currency.
func LossLimitMinor(separate bool) int64 {
	if separate {
		return 150_000
	}
	return 300_000
}

// Gather adds up the sales from one day until before another. It compares calendar days, so a sale on
// January 1 is in the new year wherever the household lives.
func Gather(sales []domain.RealizedSale, books Books, from, until time.Time) (Summary, error) {
	var out Summary
	methods, missing := map[string]bool{}, map[string]bool{}
	for _, stored := range sales {
		if day := dayOf(stored.Date); day.Before(dayOf(from)) || !day.Before(dayOf(until)) {
			continue
		}
		sale, err := books.sale(stored)
		if err != nil {
			return Summary{}, fmt.Errorf("capgains: sale %s: %w", stored.ID, err)
		}
		out.Sales = append(out.Sales, sale)
		if stored.Method != "" {
			methods[stored.Method] = true
		}
		switch sale.Left {
		case NoRate:
			missing[sale.Currency] = true
		case CostUnknown:
			out.NoCost++
		case CurrencyUnclear:
			out.Unclear++
		default:
			if err := out.add(sale); err != nil {
				return Summary{}, fmt.Errorf("capgains: add up: %w", err)
			}
		}
	}
	slices.SortFunc(out.Sales, func(a, b Sale) int {
		return cmp.Or(dayOf(b.Date).Compare(dayOf(a.Date)), cmp.Compare(a.ID, b.ID))
	})
	out.Methods, out.Missing = slices.Sorted(maps.Keys(methods)), slices.Sorted(maps.Keys(missing))
	return out, nil
}

func dayOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// sale works out one sale. Its cost and the short part of its gain follow from the other amounts after
// they are converted, so that what is shown adds up to the cent.
func (b Books) sale(stored domain.RealizedSale) (Sale, error) {
	base := b.Rates.Base
	first := b.Rates.First()
	code, known := holdings.Currency(stored.Currency, stored.Entered, cmp.Or(b.Accounts[stored.AccountID], first), first)
	zero := money.Zero(code)
	out := Sale{RealizedSale: stored, Currency: code, Received: zero, Cost: zero, Gain: zero, Short: zero, Long: zero}
	if !known {
		out.Left = CurrencyUnclear
		return out, nil
	}
	out.Received.Amount = stored.ProceedsMinor
	if stored.CostUnknown {
		out.Left = CostUnknown
		return out, nil
	}
	out.Gain.Amount, out.Long.Amount = stored.GainMinor, stored.LongTermGainMinor
	for _, amount := range []*money.Money{&out.Received, &out.Gain, &out.Long} {
		converted, err := b.Rates.Convert(*amount, base)
		if currency.NoRate(err) {
			out.Left = NoRate
			break
		}
		if err != nil {
			return out, err
		}
		*amount, out.Currency = converted, base
	}
	var err error
	if out.Short, err = out.Gain.Sub(out.Long); err != nil {
		return out, err
	}
	out.Cost, err = out.Received.Sub(out.Gain)
	return out, err
}

func (s *Summary) add(sale Sale) error {
	for _, part := range []struct {
		sum *int64
		of  money.Money
	}{
		{&s.ProceedsMinor, sale.Received}, {&s.BasisMinor, sale.Cost}, {&s.NetMinor, sale.Gain},
		{&s.ShortTermMinor, sale.Short}, {&s.LongTermMinor, sale.Long},
	} {
		sum, err := money.Add(*part.sum, part.of.Amount)
		if err != nil {
			return err
		}
		*part.sum = sum
	}
	return nil
}

// DeductibleLossMinor is how much of a net loss can offset ordinary income this
// year, and how much carries forward.
//
// Reports ok=false when the year is not a net loss, so a surface says nothing
// rather than showing "0 deductible, 0 carried forward" on a profitable year —
// two zeroes that read as a failed calculation. It does the same for a household
// whose main currency is not the US dollar, because the limit is a rule in dollars.
func (s Summary) DeductibleLossMinor(currency string, separate bool) (deduct, carry int64, ok bool) {
	if s.NetMinor >= 0 || currency != "USD" {
		return 0, 0, false
	}
	limit := LossLimitMinor(separate)
	if s.NetMinor >= -limit {
		return -s.NetMinor, 0, true
	}
	return limit, -(s.NetMinor + limit), true
}

// MixedMethods reports whether the window used more than one basis method.
func (s Summary) MixedMethods() bool { return len(s.Methods) > 1 }
