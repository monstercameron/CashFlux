// SPDX-License-Identifier: MIT

package engineenv

import (
	"errors"
	"time"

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

// RecurringVarBases returns one entry per flow, the oldest first, same-name flows
// disambiguated with a numeric suffix.
func RecurringVarBases(recs []domain.Recurring) []RecurringVarBase {
	named := names{}
	out := make([]RecurringVarBase, 0, len(recs))
	for _, r := range byAge(recs, func(r domain.Recurring) (time.Time, string) { return r.CreatedAt, r.ID }) {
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
	var in, outflow recurringview.Worth
	var inErr, outErr error
	active := 0
	household, view := d.household()
	for _, r := range d.Recurring {
		if !r.Active() || !view.Item(r.ID) || txnclassify.PaysArchived(r, household) {
			continue // nothing comes in or goes out while it is paused, or after it was cancelled
		}
		active++
		if r.Amount.IsZero() {
			continue
		}
		sum, sumErr := &in, &inErr
		if r.Amount.IsNegative() {
			sum, sumErr = &outflow, &outErr
		}
		one, err := recurringview.WorthOf(r, rates)
		if err == nil {
			one, err = one.Abs()
		}
		if err == nil && *sumErr == nil {
			*sum, err = sum.Add(one)
		}
		*sumErr = errors.Join(*sumErr, err)
	}
	if inErr == nil {
		out["recurring_monthly_in"] = major(in.PerMonth())
	}
	if outErr == nil {
		out["recurring_monthly_out"] = major(outflow.PerMonth())
	}
	if inErr == nil && outErr == nil {
		if net, err := money.Sub(in.PerMonth(), outflow.PerMonth()); err == nil {
			out["recurring_monthly_net"] = major(net)
		}
	}
	out["recurring_count"] = float64(active)
	for _, b := range RecurringVarBases(d.Recurring) {
		r := b.Recurring
		if worth, err := recurringview.WorthOf(r, rates); err == nil {
			out[b.Prefix+"monthly"] = major(worth.PerMonth())
		}
		if converted, err := checkedToBase(r.Amount.Amount, r.Amount.Currency, rates); err == nil {
			out[b.Prefix+"amount"] = major(converted)
		}
	}
}
