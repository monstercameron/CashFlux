// SPDX-License-Identifier: MIT

package figures

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// balanceNames are the figures read straight from balancesheet.Series instead of running the full
// engine variable surface. net_worth is the formula "assets - liabilities", so it uses this path too.
var balanceNames = map[string]bool{
	"assets":      true,
	"liabilities": true,
}

type balanceBook struct {
	fallback    bool
	base        string
	rated       []domain.Account
	unratedBy   map[string][]domain.Account
	unratedList []string
	skipped     []domain.Account
	txns        []domain.Transaction
	cache       map[time.Time]reading
}

func (s *Source) initBalances() *balanceBook {
	if s.balance != nil {
		return s.balance
	}
	d := s.records.Data
	b := &balanceBook{
		base:  d.Rates.Base,
		cache: map[time.Time]reading{},
	}
	rated, _ := ledger.Convertible(d.Accounts, d.Rates)
	b.rated = rated
	seen := make(map[string]bool, len(d.Accounts))
	for _, a := range d.Accounts {
		if !a.CountsInNetWorth() {
			b.skipped = append(b.skipped, a)
			continue
		}
		if a.Currency == "" || a.Currency != strings.ToUpper(strings.TrimSpace(a.Currency)) ||
			(a.OpeningBalance.Currency != "" && a.OpeningBalance.Currency != a.Currency) || seen[a.ID] {
			b.fallback = true
			s.balance = b
			return b
		}
		seen[a.ID] = true
		if !d.Rates.Has(a.Currency) {
			code := strings.ToUpper(strings.TrimSpace(a.Currency))
			if b.unratedBy == nil {
				b.unratedBy = map[string][]domain.Account{}
			}
			b.unratedBy[code] = append(b.unratedBy[code], a)
		}
	}
	if len(b.unratedBy) > 0 {
		for code := range b.unratedBy {
			b.unratedList = append(b.unratedList, code)
		}
		slices.Sort(b.unratedList)
	}
	// balancesheet.Series compares t.Date.Before(cutoff) by instant, while ledger.BalancesThrough
	// compares dateutil.CalendarDayUTC(t.Date). Only clone when a transaction is not in UTC.
	b.txns = d.Transactions
	for _, t := range d.Transactions {
		if t.Date.Location() != time.UTC {
			cloned := slices.Clone(d.Transactions)
			for i := range cloned {
				cloned[i].Date = dateutil.CalendarDayUTC(cloned[i].Date)
			}
			b.txns = cloned
			break
		}
	}
	s.balance = b
	return b
}

// balances reads assets and liabilities at the end of w.Today using ledger.Convertible and
// balancesheet.Series directly, caching results per cutoff day inside this Source.
func (s *Source) balances(w Window) reading {
	if w.Today.IsZero() {
		return s.measure(w, recorded)
	}
	b := s.initBalances()
	if b.fallback {
		return s.measure(w, recorded)
	}
	day := dateutil.CalendarDayUTC(w.Today)
	cutoff := day.AddDate(0, 0, 1)
	if hit, ok := b.cache[cutoff]; ok {
		return hit
	}
	out := s.computeBalances(day, cutoff, b)
	b.cache[cutoff] = out
	return out
}

func (s *Source) computeBalances(day, cutoff time.Time, b *balanceBook) reading {
	rates := s.records.Data.Rates
	pts, err := balancesheet.Series(b.rated, b.txns, []time.Time{cutoff}, rates)
	if err != nil {
		return reading{}
	}
	// engineenv.balances() checks every account, including archived and excluded ones, and drops
	// both assets and liabilities if any account balance fails (currency mismatch or overflow).
	if len(b.skipped) > 0 {
		if _, err := ledger.BalancesThrough(b.skipped, b.txns, day); err != nil {
			return reading{}
		}
	}
	var missing map[string][]string
	if len(b.unratedList) > 0 {
		one := worth(1, 1)
		for _, code := range b.unratedList {
			unitRates := currency.Rates{Base: b.base, Rates: map[string]money.Rate{code: one}, TwoDecimals: rates.TwoDecimals}
			up, err := balancesheet.Series(b.unratedBy[code], b.txns, []time.Time{cutoff}, unitRates)
			if err != nil {
				return reading{}
			}
			if up[0].AssetsMinor != 0 {
				if missing == nil {
					missing = map[string][]string{}
				}
				missing["assets"] = append(missing["assets"], code)
			}
			if up[0].LiabilitiesMinor != 0 {
				if missing == nil {
					missing = map[string][]string{}
				}
				missing["liabilities"] = append(missing["liabilities"], code)
			}
		}
	}
	major := func(minor int64) float64 { return rates.TwoDecimals.Major(minor, b.base) }
	return reading{
		values: map[string]float64{
			"assets":      major(pts[0].AssetsMinor),
			"liabilities": major(pts[0].LiabilitiesMinor),
		},
		missing: missing,
	}
}
