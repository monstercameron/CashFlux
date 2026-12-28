// SPDX-License-Identifier: MIT

package engineenv

import (
	recurringview "github.com/monstercameron/CashFlux/internal/budgetview/recurring"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// RecurringVarNames are the fixed recurring-schedule aggregates addRecurringVars exposes.
var RecurringVarNames = []string{
	"recurring_monthly_in",  // Σ positive monthly equivalents (major units, base currency)
	"recurring_monthly_out", // Σ |negative| monthly equivalents (positive figure)
	"recurring_monthly_net", // in − out
	"recurring_count",       // number of scheduled flows
}

// RecurringVarFields are the per-flow metric suffixes exposed on the surface.
var RecurringVarFields = []string{"monthly", "amount"}

// RecurringVarBase pairs a recurring flow with the disambiguated variable prefix its
// values are keyed under ("recurring_<slug>_"). Single source of truth for per-flow
// variable naming — the flow's stable identity on the formula surface.
type RecurringVarBase struct {
	Recurring domain.Recurring
	Prefix    string
}

// RecurringVarBases returns one entry per flow, in stable order, same-name flows
// disambiguated with a numeric suffix.
func RecurringVarBases(recs []domain.Recurring) []RecurringVarBase {
	named := names{}
	out := make([]RecurringVarBase, 0, len(recs))
	for _, r := range recs {
		slug := named.next(r.Label)
		if slug == "" {
			continue
		}
		out = append(out, RecurringVarBase{Recurring: r, Prefix: "recurring_" + slug + "_"})
	}
	return out
}

// addRecurringVars exposes the recurring schedule as engine variables: the fixed
// monthly aggregates (in/out/net/count) plus, per flow, recurring_<slug>_monthly
// (its signed monthly equivalent) and recurring_<slug>_amount (its signed
// per-occurrence amount). Money is FX-converted to the base currency, major units.
// Monthly totals sum exact yearly amounts in base and round once at the end,
// matching the Bills page and kernel (#533).
func addRecurringVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates) {
	if rates.Base == "" {
		rates.Base = "USD"
	}
	var in, outflow flowSum
	active := 0
	household, view := d.household()
	for _, r := range d.Recurring {
		if !r.Active() || !view.Item(r.ID) || txnclassify.PaysArchived(r, household) {
			continue // nothing comes in or goes out while it is paused, or after it was cancelled
		}
		active++
		month, year, hasYear, err := recurringWorthBase(r, rates)
		switch {
		case err != nil && r.Amount.Amount > 0:
			in.err = err
		case err != nil && r.Amount.Amount < 0:
			outflow.err = err
		case err != nil:
		case month > 0 || month == 0 && year > 0:
			in.add(month, year, hasYear)
		case month < 0 || year < 0:
			if month, err = money.Neg(month); err != nil {
				outflow.err = err
				continue
			}
			year, err = money.Neg(year)
			outflow.add(month, year, hasYear && err == nil)
		}
	}
	comes, inErr := in.eachMonth()
	if inErr == nil {
		out["recurring_monthly_in"] = major(comes)
	}
	goes, outErr := outflow.eachMonth()
	if outErr == nil {
		out["recurring_monthly_out"] = major(goes)
	}
	if inErr == nil && outErr == nil {
		if net, err := money.Sub(comes, goes); err == nil {
			out["recurring_monthly_net"] = major(net)
		}
	}
	out["recurring_count"] = float64(active)
	for _, b := range RecurringVarBases(d.Recurring) {
		r := b.Recurring
		if monthVal, _, _, err := recurringWorthBase(r, rates); err == nil {
			out[b.Prefix+"monthly"] = major(monthVal)
		}
		if converted, err := checkedToBase(r.Amount.Amount, r.Amount.Currency, rates); err == nil {
			out[b.Prefix+"amount"] = major(converted)
		}
	}
}

// flowSum adds up what flows come to in a year, and in a month for when a year is not known.
type flowSum struct {
	month, year int64
	noYear      bool
	err         error
}

func (s *flowSum) add(month, year int64, hasYear bool) {
	var err error
	if s.month, err = money.Add(s.month, month); err != nil {
		s.err = err
	}
	if s.noYear = s.noYear || !hasYear; s.noYear {
		return
	}
	s.year, err = money.Add(s.year, year)
	s.noYear = err != nil
}

// eachMonth rounds once, at the end.
func (s flowSum) eachMonth() (int64, error) {
	if s.err != nil || s.noYear {
		return s.month, s.err
	}
	return money.MulDiv(s.year, 1, 12, money.RoundHalfAwayFromZero)
}

// recurringWorthBase returns a flow's signed monthly and yearly amounts in
// rates.Base, matching dues.Book.Worth: exact yearly amount converted first,
// then divided by 12 once (half away from zero). Falls back to MonthlyEquivalent
// only when the yearly product overflows int64.
func recurringWorthBase(r domain.Recurring, rates currency.Rates) (monthly, yearly int64, hasYear bool, err error) {
	if y, yErr := money.Mul(r.Amount.Amount, r.Cadence.TimesAYear()); yErr == nil {
		yearly, err = checkedToBase(y, r.Amount.Currency, rates)
		if err != nil {
			return 0, 0, false, err
		}
		m, mErr := money.MulDiv(yearly, 1, 12, money.RoundHalfAwayFromZero)
		if mErr != nil {
			return 0, 0, false, mErr
		}
		return m, yearly, true, nil
	}
	m, mErr := recurringview.MonthlyEquivalent(r)
	if mErr != nil {
		return 0, 0, false, mErr
	}
	converted, cErr := checkedToBase(m, r.Amount.Currency, rates)
	if cErr != nil {
		return 0, 0, false, cErr
	}
	return converted, 0, false, nil
}
