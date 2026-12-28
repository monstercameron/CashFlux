// SPDX-License-Identifier: MIT

package engineenv

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/planning"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// PlanningData is the persisted planning policy the wasm layer feeds in (from PlanningConfig), so
// the pure engine can expose it as variables. What the cash should not fall below is Data.Keep.
type PlanningData struct {
	RunwayDays     int
	ForecastMonths int
}

// AllocData is the allocate-page plan the wasm layer feeds in (from the persisted AllocConfig),
// so the pure engine can expose the plan as variables. Amounts are minor units of the base
// currency.
type AllocData struct {
	AmountMinor  int64
	ReserveMinor int64
	MaxPerMinor  int64
}

// PlanningVarNames are the fixed planning-policy variables addPlanningVars exposes.
var PlanningVarNames = []string{
	"runway_buffer",    // cash-runway liquidity floor (major units, base currency)
	"runway_days",      // cash-runway projection horizon in days
	"forecast_horizon", // net-worth forecast horizon in months
}

// PlanVarFields are the per-plan metric suffixes exposed on the surface.
var PlanVarFields = []string{"end", "monthly", "runway"}

// PlanVarBase pairs a plan with the disambiguated variable prefix its values are keyed under
// ("plan_<slug>_"). Single source of truth for per-plan variable naming.
type PlanVarBase struct {
	Plan   domain.Plan
	Prefix string
}

// PlanVarBases returns one entry per saved plan, in stable order, same-name plans disambiguated.
func PlanVarBases(plans []domain.Plan) []PlanVarBase {
	named := names{}
	out := make([]PlanVarBase, 0, len(plans))
	for _, p := range plans {
		slug := named.next(p.Name)
		if slug == "" {
			continue
		}
		out = append(out, PlanVarBase{Plan: p, Prefix: "plan_" + slug + "_"})
	}
	return out
}

// addPlanningVars exposes the planning policy + each saved what-if plan as engine variables:
// runway_buffer from the amount to keep, runway_days / forecast_horizon from the config, and per plan
// plan_<slug>_end (projected end-of-horizon balance, major units), plan_<slug>_monthly (net
// monthly change), plan_<slug>_runway (months until the balance depletes, 0 if it never does).
func addPlanningVars(out map[string]float64, d Data, major func(int64) float64) {
	if keep, err := (safespend.Household{Keep: d.Keep, Rates: d.Rates}).Wanted(); err == nil {
		out["runway_buffer"] = major(keep)
	}
	out["runway_days"] = float64(d.Planning.RunwayDays)
	out["forecast_horizon"] = float64(d.Planning.ForecastMonths)
	for _, base := range PlanVarBases(d.Plans) {
		result, err := planning.EvaluateChecked(base.Plan)
		if err != nil {
			continue
		}
		out[base.Prefix+"end"] = major(result.EndBalance)
		out[base.Prefix+"monthly"] = major(result.MonthlyNet)
		if result.Depletes {
			out[base.Prefix+"runway"] = result.RunwayMonths
		} else {
			out[base.Prefix+"runway"] = 0
		}
	}
}

// AllocVarNames are the fixed allocate-plan variables addAllocVars exposes, in a stable order.
var AllocVarNames = []string{
	"alloc_amount",            // total the user is putting to work (major units, base currency)
	"alloc_reserve",           // amount held back from the split (emergency buffer)
	"alloc_max_per",           // per-destination cap (0 = uncapped)
	"alloc_allocatable",       // amount − reserve, floored at 0 (what actually gets split)
	"alloc_reserved_pct",      // reserve ÷ amount × 100 (0 when amount is 0)
	"alloc_destination_count", // eligible places to put money (asset accounts + interest-bearing debts + goals)
}

// addAllocVars exposes the persisted allocate plan as fixed alloc_* variables, so a plan figure
// (how much you're allocating, what you're holding back, how many destinations qualify) can be
// referenced in a formula or dashboard widget. Derived purely from Data — amounts from the
// plan config, the destination count from the eligible accounts/goals.
func addAllocVars(out map[string]float64, d Data, major func(int64) float64) {
	amount := major(d.Alloc.AmountMinor)
	reserve := major(d.Alloc.ReserveMinor)
	allocatable := max(d.Alloc.AmountMinor-d.Alloc.ReserveMinor, 0)
	reservedPct := 0.0
	if d.Alloc.AmountMinor > 0 {
		reservedPct = float64(d.Alloc.ReserveMinor) / float64(d.Alloc.AmountMinor) * 100
		if reservedPct < 0 {
			reservedPct = 0
		}
		if reservedPct > 100 {
			reservedPct = 100
		}
	}
	// Eligible destinations: non-archived asset accounts + interest-bearing liabilities (or ones a
	// goal pays off) + non-archived goals that do not pay off a debt — matching allocation.
	destinations := 0
	debtWithGoal := map[string]bool{}
	goalCount := 0
	for _, g := range d.Goals {
		if debt, pays := goalplan.DebtOf(g, d.Accounts); pays {
			debtWithGoal[debt.ID] = true
			continue
		}
		goalCount++
	}
	for _, a := range d.Accounts {
		if a.Archived {
			continue
		}
		if a.Class == domain.ClassLiability {
			if r, ok := a.RateAPROn(d.Now); (ok && r > 0) || debtWithGoal[a.ID] {
				destinations++
			}
			continue
		}
		destinations++
	}
	destinations += goalCount

	out["alloc_amount"] = amount
	out["alloc_reserve"] = reserve
	out["alloc_max_per"] = major(d.Alloc.MaxPerMinor)
	out["alloc_allocatable"] = major(allocatable)
	out["alloc_reserved_pct"] = reservedPct
	out["alloc_destination_count"] = float64(destinations)
}
