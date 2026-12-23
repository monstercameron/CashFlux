// SPDX-License-Identifier: MIT

package engineenv

// This file exposes the financial-health model as engine variables: each of the
// six factor scores (0–100) and its EXACT post-renormalization weight as atoms,
// plus the deficit penalty and two informative raw values. The overall score is
// deliberately NOT an atom — it is the health_score MOLECULE in DefaultMolecules,
// a real formula over these atoms (round(Σ score×weight) − penalty, clamped) —
// so the headline number is auditable via Explain, referenceable in any formula
// or dashboard widget, and even re-weightable by editing the molecule. The
// inputs derivation (HealthInputs) is the single source shared by the /health
// screen, the dashboard tile, and these variables, so they can never disagree.

import (
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// HealthVarNames are the fixed health atoms addHealthVars exposes, in a stable
// order: a score + weight pair per factor, the penalty, and two raw values.
var HealthVarNames = []string{
	"health_savings", "health_savings_weight",
	"health_emergency", "health_emergency_weight",
	"health_debt", "health_debt_weight",
	"health_budget", "health_budget_weight",
	"health_utilization", "health_utilization_weight",
	"health_trend", "health_trend_weight",
	"health_penalty",          // flat deduction when spending exceeds income (else 0)
	"typical_income",          // what comes in in an average month: the last three finished ones
	"typical_spending",        // what is spent in one, less refunds
	"typical_cost",            // that and the payments to loans
	"health_emergency_months", // liquid cash ÷ typical_cost
	"health_obligation_pct",   // Σ liability minimum payments ÷ monthly income (%)
}

func init() { Names = append(Names, HealthVarNames...) }

// healthFactorVar maps a healthscore factor key to its atom base name.
func healthFactorVar(key string) string {
	switch key {
	case "nw-trend":
		return "health_trend"
	default:
		return "health_" + key
	}
}

// WithPreferences sets the settings budgets are judged with, so that a budget kept here is one that is
// kept on the budgets page.
func (d Data) WithPreferences(p prefs.Prefs) Data {
	d.WeekStart, d.PoolRollover = p.WeekStartWeekday(), p.BudgetRolloverLeftover
	d.PayCycleAnchor = p.PayAnchor()
	return d
}

// HealthInputs derives the financial-health signals from the fundamental Data. The figures come from
// healthscore.MeasureOn, which the health page uses as well. A figure with an amount that has no
// exchange rate is unavailable here, because no reader of these variables could name the currency.
func HealthInputs(d Data) healthscore.Inputs {
	return HealthMeasures(d).Inputs(false)
}

// HealthMeasures works out the figures behind the health score, with what they are made of, as of the
// day of Now.
func HealthMeasures(d Data) healthscore.Measures {
	if d.Rates.Base == "" {
		d.Rates.Base = "USD"
	}
	netted := d.budgetLedger()
	return healthscore.MeasureOn(healthscore.Records{
		Accounts: d.Accounts, Budgets: d.Budgets,
		View: budgeting.ViewInput{
			Ledger: &netted, Transactions: d.Transactions, Categories: d.Categories, Recurring: d.Recurring,
			Rates: d.Rates, Base: d.Rates.Base, PoolRollover: d.PoolRollover,
			Period: budgeting.ViewPeriod{WeekStart: d.WeekStart, PayCycleAnchor: d.PayCycleAnchor},
		},
	}, d.Now, false)
}

// HealthAtoms returns the figures of HealthVarNames, and the measures they come from. A figure that cannot
// be worked out is not in the map.
func HealthAtoms(d Data) (map[string]float64, healthscore.Measures) {
	out := make(map[string]float64, len(HealthVarNames))
	return out, addHealthVars(out, d)
}

// addHealthVars runs the health model over the shared HealthInputs derivation
// and exposes each factor's score + exact weight (zero when inapplicable or in
// the not-enough-data case), the deficit penalty, and the two raw values. The
// health_score molecule then reproduces healthscore.Evaluate's headline exactly
// (guarded by healthscore.TestWeightFormulaIdentity and this package's tests).
func addHealthVars(out map[string]float64, d Data) healthscore.Measures {
	for _, name := range HealthVarNames {
		out[name] = 0
	}
	measured := HealthMeasures(d)
	in := measured.Inputs(false)
	r := healthscore.Evaluate(in)
	for name, amount := range map[string]money.Money{
		"typical_income": measured.Typical.Income, "typical_spending": measured.Typical.Spending, "typical_cost": measured.Typical.Cost,
	} {
		if out[name] = currency.MajorFromMinor(amount.Amount, d.Rates.Base); len(measured.Typical.Missing) > 0 {
			delete(out, name)
		}
	}
	for _, f := range r.Factors {
		name := healthFactorVar(f.Key)
		out[name] = float64(f.Score)
		out[name+"_weight"] = f.Weight
	}
	if r.NegativeCashFlow {
		out["health_penalty"] = healthscore.NegativeCashFlowPenalty
	}
	out["health_emergency_months"] = in.EmergencyMonths
	out["health_obligation_pct"] = float64(in.ObligationRatioPct)
	for key := range in.Unavailable {
		name := healthFactorVar(key)
		delete(out, name)
		delete(out, name+"_weight")
		switch key {
		case "savings":
			delete(out, "health_penalty")
		case "emergency":
			delete(out, "health_emergency_months")
		case "debt":
			delete(out, "health_obligation_pct")
		}
	}
	return measured
}
