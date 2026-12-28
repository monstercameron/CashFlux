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
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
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
	"typical_cost",            // that, the payments to loans and what is paid to cards beyond what was bought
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
	return healthscore.MeasureOn(healthRecords(&d), d.Now, false)
}

func healthRecords(d *Data) healthscore.Records {
	if d.Rates.Base == "" {
		d.Rates.Base = "USD"
	}
	netted := d.budgetLedger()
	return healthscore.Records{
		Accounts: d.Accounts, Budgets: d.Budgets,
		View: budgeting.ViewInput{
			Ledger: &netted, Transactions: d.Transactions, Accounts: d.Accounts, Categories: d.Categories, Recurring: d.Recurring,
			Rates: d.Rates, Base: d.Rates.Base, PoolRollover: d.PoolRollover, HouseholdMethod: d.HouseholdMethod, Everyday: d.Everyday, Given: d.Given,
			Period: budgeting.ViewPeriod{WeekStart: d.WeekStart, PayCycleAnchor: d.PayCycleAnchor},
		},
	}
}

// TypicalVarNames are the figures of an average month.
var TypicalVarNames = []string{"typical_income", "typical_spending", "typical_cost"}

// TypicalAtoms returns the figures of an average month, as HealthAtoms does, without working out the
// budgets, cards and balances that the health score needs too.
func TypicalAtoms(d Data) (map[string]float64, cashflow.TypicalMonth) {
	typical := healthscore.MeasureKept(healthRecords(&d), d.Now, false).Typical
	out := make(map[string]float64, len(TypicalVarNames))
	addTypical(out, typical, d.Rates)
	return out, typical
}

// addTypical adds an average month. With an amount that has no exchange rate none of it is known.
func addTypical(out map[string]float64, typical cashflow.TypicalMonth, rates currency.Rates) {
	for i, amount := range []money.Money{typical.Income, typical.Spending, typical.Cost} {
		if len(typical.Missing) > 0 {
			delete(out, TypicalVarNames[i])
			continue
		}
		out[TypicalVarNames[i]] = rates.TwoDecimals.Major(amount.Amount, rates.Base)
	}
}

// HealthAtoms returns the figures of HealthVarNames, and the measures they come from. A figure that cannot
// be worked out is not in the map. As on the Health page, a figure counts without the amounts that have no
// exchange rate, and HealthMissing names their currencies. An average month is only whole or not known.
func HealthAtoms(d Data) (map[string]float64, healthscore.Measures) {
	out, measured := make(map[string]float64, len(HealthVarNames)), HealthMeasures(d)
	fillHealth(out, measured, measured.Inputs(true), d.Rates)
	return out, measured
}

// HealthMissing returns the currencies, sorted, that the figures of HealthAtoms leave out because they have no
// exchange rate, and all of them together for the score. The weights depend on which factors count, so
// they leave out what the score does.
func HealthMissing(measured healthscore.Measures) (byName map[string][]string, all []string) {
	byName = map[string][]string{}
	factors := healthscore.Evaluate(healthscore.Inputs{}).Factors
	for _, f := range factors {
		codes := measured.Of(f.Key).Missing
		byName[healthFactorVar(f.Key)] = codes
		all = append(all, codes...)
	}
	slices.Sort(all)
	all = slices.Compact(all)
	for _, f := range factors {
		byName[healthFactorVar(f.Key)+"_weight"] = all
	}
	byName["health_penalty"] = measured.Kept.Missing
	byName["health_emergency_months"] = measured.Reserve.Missing
	byName["health_obligation_pct"] = measured.Payments.Missing
	return byName, all
}

// addHealthVars runs the health model over the shared HealthInputs derivation
// and exposes each factor's score + exact weight (zero when inapplicable or in
// the not-enough-data case), the deficit penalty, and the two raw values. The
// health_score molecule then reproduces healthscore.Evaluate's headline exactly
// (guarded by healthscore.TestWeightFormulaIdentity and this package's tests).
func addHealthVars(out map[string]float64, d Data) {
	measured := HealthMeasures(d)
	fillHealth(out, measured, measured.Inputs(false), d.Rates)
}

func fillHealth(out map[string]float64, measured healthscore.Measures, in healthscore.Inputs, rates currency.Rates) {
	for _, name := range HealthVarNames {
		out[name] = 0
	}
	r := healthscore.Evaluate(in)
	addTypical(out, measured.Typical, rates)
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
}
