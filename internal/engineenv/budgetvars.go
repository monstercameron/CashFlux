// SPDX-License-Identifier: MIT

package engineenv

import (
	"cmp"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// BudgetVarFields are the per-budget metric suffixes exposed on the surface, so a
// budget "Groceries" contributes budget_groceries_limit / _spent / _remaining / _over
// / _percent. Shared with the widget/formula catalog so the picker matches the surface.
var BudgetVarFields = []string{"limit", "spent", "remaining", "over", "percent"}

// EverydayVarPrefix starts the variables of the everyday amount of the flex method. No single budget can have
// them, whatever it is called.
const EverydayVarPrefix = "everyday_"

// BudgetVarBase pairs a budget with the disambiguated variable prefix its values are
// keyed under ("budget_<slug>_"). It is the single source of truth for per-budget
// variable naming — both the surface builder (addBudgetVars) and the discoverability
// catalog build from it, so the names they show always match the names that resolve.
type BudgetVarBase struct {
	Budget domain.Budget
	Prefix string // e.g. "budget_groceries_"
}

// BudgetVarBases returns one entry per named budget, in stable order, with same-name
// budgets disambiguated by a numeric suffix (…_2, …_3). Budgets whose name has no
// alphanumerics (so no usable slug) are skipped.
func BudgetVarBases(budgets []domain.Budget) []BudgetVarBase {
	named := names{}
	out := make([]BudgetVarBase, 0, len(budgets))
	for _, b := range budgets {
		slug := named.next(cmp.Or(b.VarName, b.Name))
		if slug == "" {
			continue
		}
		out = append(out, BudgetVarBase{Budget: b, Prefix: "budget_" + slug + "_"})
	}
	return out
}

// BudgetVarSlug exposes the slugging used for per-budget variable names, so the UI can
// preview the handle a name/var-name will produce (must match what the surface resolves).
func BudgetVarSlug(s string) string { return budgetVarSlug(s) }

// addBudgetVars exposes each budget as its own set of named variables, so a formula or
// dashboard widget can reference a specific budget directly — e.g. budget_groceries_remaining
// or budget_rent_percent. Each budget contributes, keyed by a slug of its name:
//
//   - budget_<slug>_limit      the budget's limit (major units, base currency)
//   - budget_<slug>_spent      spent in the budget's own current period
//   - budget_<slug>_remaining  limit − spent (may be negative when overspent)
//   - budget_<slug>_over       overspend = max(0, spent − limit)
//   - budget_<slug>_percent    spent ÷ limit × 100 (0 when limit is 0)
//
// Spent is measured over the budget's OWN period window (monthly/weekly/…), anchored to
// the caller's week start, so it matches what the Budgets screen shows. Name collisions
// are disambiguated with a numeric suffix (…_2, …_3) in stable budget order.
// Failed spending leaves its derived variables absent, so formulas and task
// conditions cannot mistake unknown spending for a real zero. The limit remains known.
//
// In the flex method only the everyday amount is a budget. It has the same fields under
// EverydayVarPrefix, and the single budgets have no values.
func addBudgetVars(out map[string]float64, d Data, major func(int64) float64) {
	if everyday, ok := d.BudgetInput().EverydayBudget(); ok && everyday.Valid {
		limit, spent := major(everyday.Status.Limit.Amount), major(everyday.Status.Spent.Amount)
		out[EverydayVarPrefix+"limit"], out[EverydayVarPrefix+"spent"] = limit, spent
		out[EverydayVarPrefix+"remaining"], out[EverydayVarPrefix+"over"] = limit-spent, max(spent-limit, 0)
		out[EverydayVarPrefix+"percent"] = spent / limit * 100 // there is no everyday amount of zero
	}
	for _, base := range BudgetVarBases(budgeting.OneByOne(d.Budgets, d.HouseholdMethod)) {
		observation := observeBudget(base.Budget, d, major)
		out[base.Prefix+"limit"] = observation.Limit
		if !observation.SpendingKnown {
			continue
		}
		out[base.Prefix+"spent"] = observation.Spent
		out[base.Prefix+"remaining"] = observation.Remaining
		out[base.Prefix+"over"] = observation.Over
		out[base.Prefix+"percent"] = observation.Percent
	}
}

// addRemainingDiscretionary computes what is still available to spend, the sum of max(0, limit − spent)
// over each budget's own period, in major units of the base currency. The daily_allowance molecule (BG8)
// divides it by days_left. One budget that cannot be worked out leaves no sum to state.
func addRemainingDiscretionary(out map[string]float64, d Data, major func(int64) float64) {
	if d.HouseholdMethod == budgeting.MethodFlex {
		if everyday, ok := d.BudgetInput().EverydayBudget(); ok && everyday.Valid {
			out["remaining_discretionary"] = major(max(everyday.Status.Remaining.Amount, 0))
		}
		return
	}
	var remaining int64
	for _, b := range d.Budgets {
		bs, be := budgeting.RangeOn(b, d.Now, d.WeekStart, d.PayCycleAnchor)
		spent, err := budgeting.Spent(b, d.budgetLedger(), bs, be, d.Rates)
		if err != nil {
			return
		}
		left, err := money.Sub(b.Limit.Amount, spent.Amount)
		if err != nil {
			return
		}
		if left, err = checkedToBase(left, spent.Currency, d.Rates); err != nil {
			return
		}
		if remaining, err = money.Add(remaining, max(left, 0)); err != nil {
			return
		}
	}
	out["remaining_discretionary"] = major(remaining)
}

// BudgetInput returns what evaluating a budget the way the page Budgets does needs.
func (d Data) BudgetInput() budgeting.ViewInput {
	recurring := d.BudgetBills
	if recurring == nil {
		recurring = d.Recurring
	}
	return budgeting.ViewInput{
		Ledger: &d.Ledger, Transactions: d.Transactions, Accounts: d.Accounts, Categories: d.Categories, Recurring: recurring,
		Rates: d.Rates, Base: d.Rates.Base, PoolRollover: d.PoolRollover, HouseholdMethod: d.HouseholdMethod, Everyday: d.Everyday, Given: d.Given, Matched: d.Matched,
		Period: budgeting.ViewPeriod{Anchor: d.Now, Now: d.Now.Add(12 * time.Hour), WeekStart: d.WeekStart, PayCycleAnchor: d.PayCycleAnchor},
	}
}

// BudgetVars returns the per-budget variable overrides for a formula evaluated in a
// single budget's CONTEXT (a cover amount is evaluated in the destination's context; a
// source weight in that source's). It exposes the budget's own spent / limit /
// remaining / overspend / percent (major units), plus each of its NUMBER custom fields
// as cf_budget_<key> bound to THIS budget's value (rather than the household sum that
// Vars folds in). Layer these on top of Vars() with Merge so a cover formula can
// reference both household aggregates and this budget's own specifics.
//
//   - remaining = limit − spent (negative when over)
//   - overspend = max(0, spent − limit)  (0 when on/under budget)
//   - percent   = spent / limit × 100     (0 when limit is 0)
func BudgetVars(b domain.Budget, spentMajor, limitMajor float64, defs []customfields.Def) map[string]float64 {
	remaining := limitMajor - spentMajor
	overspend := 0.0
	if remaining < 0 {
		overspend = -remaining
	}
	percent := 0.0
	if limitMajor != 0 {
		percent = spentMajor / limitMajor * 100
	}
	out := map[string]float64{
		"spent":     spentMajor,
		"limit":     limitMajor,
		"remaining": remaining,
		"overspend": overspend,
		"percent":   percent,
	}
	for _, def := range defs {
		if def.EntityType != "budget" || def.Type != customfields.TypeNumber {
			continue
		}
		if v, ok := numFrom(b.Custom, def.Key); ok {
			out["cf_budget_"+def.Key] = v
		}
	}
	return out
}
