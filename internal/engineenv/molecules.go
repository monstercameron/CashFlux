// SPDX-License-Identifier: MIT

package engineenv

import (
	"log/slog"
	"sync"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/formula"
)

// WithDefaultMolecules returns the built-in compound variables with the household's own laid over
// them: one with a built-in's name replaces it, any other is added after them.
func WithDefaultMolecules(own []domain.Molecule) []domain.Molecule {
	out := DefaultMolecules()
	position := make(map[string]int, len(out)+len(own))
	for i, m := range out {
		position[m.Name] = i
	}
	for _, m := range own {
		if i, ok := position[m.Name]; ok {
			out[i] = m
			continue
		}
		position[m.Name] = len(out)
		out = append(out, m)
	}
	return out
}

// DefaultMolecules are the built-in compound variables, defined as formulas over
// atoms. Editing or extending these (persisted in the dataset) reshapes the
// derived figures without code changes — and keeps them auditable.
func DefaultMolecules() []domain.Molecule {
	return []domain.Molecule{
		{Name: "net_worth", Formula: "assets - liabilities", Doc: "Everything you own minus everything you owe."},
		{Name: "cashflow_net", Formula: "income - expense", Doc: "Net cash flow for the period (income minus spending)."},
		{Name: "savings_rate", Formula: "clamp(safediv(income - expense, income, 0) * 100, -100, 100)", Doc: "Percent of income kept this period."},
		{Name: "safe_to_spend", Formula: "liquid_cash - max(overdrawn_cash, 0) - max(bills_due, 0) - max(aside_in_cash, 0) - max(goal_needs, 0) - max(planned_transfers, 0) - max(kept_back, 0)", Doc: "Liquid cash less overdrawn cash accounts, less this month's bills, less what is set aside for goals in it, less what goals still need this month, less what is still to be transferred, less what you want to keep at all times."},
		{Name: "unreserved_cash", Formula: "liquid_cash - max(aside_in_cash, 0)", Doc: "Liquid cash that is not set aside for a goal."},
		// BG8: one behavioral number, recomputed daily — the discretionary money still
		// available divided by the days left in the period ("$23/day until the 1st").
		// safediv falls back to 0 when the period has ended (days_left == 0), so a spent
		// period reads as $0/day rather than dividing by zero.
		{Name: "daily_allowance", Formula: "safediv(remaining_discretionary, days_left, 0)", Doc: "How much you can spend per day for the rest of the period — money left across your budgets divided by the days remaining."},
		{Name: "credit_utilization", Formula: "clamp(safediv(revolving_balance, credit_limit_total, 0) * 100, 0, 100)", Doc: "Percent of your total credit-card limit you're using (30%+ starts to weigh on a credit score)."},
		{Name: "debt_to_asset_pct", Formula: "clamp(safediv(liabilities, assets, 0) * 100, 0, 1000)", Doc: "What you owe as a percent of what you own — lower is healthier."},
		// The financial-health score IS this formula: each health_* factor is a 0–100
		// atom scored in Go (internal/healthscore), each _weight atom is that factor's
		// exact share after inapplicable factors are dropped and re-normalized, and
		// health_penalty is the flat deficit deduction. Because it's a molecule, the
		// derivation is auditable (Explain) and a household can even re-weight its own
		// score by editing this formula — the /health page reads THIS value.
		{Name: "health_score", Formula: "clamp(round(health_savings*health_savings_weight + health_emergency*health_emergency_weight + health_debt*health_debt_weight + health_budget*health_budget_weight + health_utilization*health_utilization_weight + health_trend*health_trend_weight) - health_penalty, 0, 100)", Doc: "Your 0–100 financial-health score — the weighted blend of the six factor scores, minus a penalty when spending exceeds income."},
		// The credit-health proxy IS this formula, like health_score above: three
		// credit_* factor atoms scored in Go (internal/credithealth) blended by
		// their exact normalized weights. floor (not round) mirrors the model's
		// truncation. The /credit page reads THIS value.
		{Name: "credit_proxy", Formula: "clamp(floor(credit_util_score*credit_util_weight + credit_ontime_score*credit_ontime_weight + credit_age_score*credit_age_weight), 0, 100)", Doc: "Your 0–100 credit-health estimate — utilization, on-time payments, and account age blended by weight. A local proxy, not a FICO score."},
	}
}

// Vars computes the full variable surface: the atoms, then the molecule
// formulas evaluated over the running map. Molecules may reference atoms and
// each other in ANY declaration order — persisted customs load in name order,
// not dependency order, so the pass runs to a fixpoint: molecules that fail
// (typically on a not-yet-evaluated sibling) are retried while passes make
// progress. Cycles and unknown references never resolve; those are logged
// (once per distinct failure) rather than silently dropped, because every
// downstream reader of a missing name sees a quiet 0. A molecule may never
// overwrite an atom: enforcing that here — not just in the Studio create form
// — closes every write path, including dataset import, which persists
// molecules unvalidated. Money figures are major units of the base currency.
// Deterministic for a given Data.
func Vars(d Data) map[string]float64 {
	if d.Ledger == nil {
		d.Ledger = d.budgetLedger()
	}
	out := computeAtoms(d)
	mols := d.Molecules
	if len(mols) == 0 {
		mols = DefaultMolecules()
	}
	atoms := reserved(d)
	for name := range out {
		atoms[name] = true
	}
	pending := make([]domain.Molecule, 0, len(mols))
	for _, m := range mols {
		if atoms[m.Name] {
			warnMoleculeOnce(m.Name, "molecule shadows an atom; ignored", nil)
			continue
		}
		pending = append(pending, m)
	}
	errs := make(map[string]error, len(pending))
	for len(pending) > 0 {
		next := pending[:0:0]
		for _, m := range pending {
			v, err := formula.Eval(m.Formula, formula.Env{Vars: out})
			if err != nil {
				errs[m.Name] = err
				next = append(next, m)
				continue
			}
			switch t := v.(type) {
			case float64:
				out[m.Name] = t
			case bool:
				out[m.Name] = 0
				if t {
					out[m.Name] = 1
				}
			}
		}
		if len(next) == len(pending) {
			// A full pass resolved nothing: what's left is cyclic, references an
			// unknown name, or genuinely errors. Surface it and stop.
			for _, m := range next {
				warnMoleculeOnce(m.Name, "molecule failed to evaluate", errs[m.Name])
			}
			break
		}
		pending = next
	}
	return out
}

// reserved are the names that no molecule can have. An atom that is not available keeps its name: a molecule
// that took it would replace a failed calculation with a safe zero.
func reserved(d Data) map[string]bool {
	out := map[string]bool{}
	add := func(prefix string, names []string) {
		for _, name := range names {
			out[prefix+name] = true
		}
	}
	for _, names := range [][]string{atomNames, BillsSmartVarNames, ReportsVarNames, NetWorthVarNames, HealthVarNames, CreditVarNames, RecurringVarNames} {
		add("", names)
	}
	add(EverydayVarPrefix, BudgetVarFields)
	for _, base := range BudgetVarBases(d.Budgets) {
		add(base.Prefix, BudgetVarFields)
	}
	for _, base := range RecurringVarBases(d.Recurring) {
		add(base.Prefix, RecurringVarFields)
	}
	for _, base := range AccountVarBases(d.Accounts) {
		add(base.Prefix, AccountVarFields)
	}
	for _, base := range DebtVarBases(d.Accounts) {
		add(base.Prefix, DebtVarFields)
	}
	for _, base := range GoalVarBases(d.Goals) {
		add(base.Prefix, GoalVarFields)
	}
	for _, base := range PlanVarBases(d.Plans) {
		add(base.Prefix, PlanVarFields)
	}
	for _, base := range PoolVarBases(d.Pools) {
		add(base.Prefix, PoolVarFields)
	}
	for _, base := range GroupVarBases(d.Groups) {
		add(base.Prefix, GroupVarFields)
	}
	for _, base := range EventVarBases(d.Events) {
		add(base.Prefix, EventVarFields)
	}
	return out
}

// warnedMolecules dedupes molecule warnings: Vars runs on every render (and
// per month in chart loops), so a broken molecule would otherwise flood the
// log with the same line. One warning per distinct (name, failure) is enough.
var warnedMolecules sync.Map

func warnMoleculeOnce(name, msg string, err error) {
	key := name + "|" + msg
	if err != nil {
		key += "|" + err.Error()
	}
	if _, seen := warnedMolecules.LoadOrStore(key, true); seen {
		return
	}
	if err != nil {
		slog.Warn("engineenv: "+msg, "molecule", name, "err", err)
		return
	}
	slog.Warn("engineenv: "+msg, "molecule", name)
}

// Derivation explains how one variable is produced — the audit record. For a
// molecule it carries the formula and the value of each variable the formula
// references (the atoms it's built from); for an atom it carries a source note.
type Derivation struct {
	Name    string
	Kind    string             // "atom" | "molecule" | "custom"
	Formula string             // molecule only
	Source  string             // atom/custom only
	Value   float64            // the resolved value
	Inputs  map[string]float64 // molecule only: referenced var → its value
}

// atomSources documents each atom's fundamental reduction (for the audit).
var atomSources = map[string]string{
	"assets":                   "Σ FX-converted balances of non-archived asset accounts",
	"liabilities":              "Σ magnitudes of non-archived liability-account balances",
	"liquid_cash":              "Σ balances of non-archived cash-type accounts",
	"overdrawn_cash":           "Σ amounts owed on overdrawn cash accounts",
	"income":                   "Σ positive non-transfer transactions in the period",
	"expense":                  "Σ |negative non-transfer transactions| in the period",
	"cash_runway_days":         "How many days liquid cash lasts at the trailing 3-month burn (0 = not applicable: no burn, or already overdrawn)",
	"income_count":             "count of income transactions in the period",
	"expense_count":            "count of expense transactions in the period",
	"bills_due":                "Σ bills that still have to be paid from cash until the end of this month, late ones included",
	"goal_needs":               "Σ prorated monthly goal contributions",
	"aside_in_cash":            "Σ set aside for goals in the accounts that hold your liquid cash, for each account at most what it holds",
	"planned_transfers":        "Σ shared out and still to be transferred out of your liquid cash",
	"kept_back":                "What stays of your liquid cash because you want to have an amount at all times",
	"earmarked_total":          "Σ virtual goal earmarks (reserved-in-place, uncommitted)",
	"accounts":                 "count of non-archived accounts",
	"asset_accounts":           "count of non-archived asset-class accounts",
	"liability_accounts":       "count of non-archived liability-class accounts",
	"debt_count":               "count of non-archived liability accounts",
	"revolving_balance":        "Σ magnitudes of non-archived credit-card balances",
	"credit_limit_total":       "Σ credit limits of non-archived credit-card accounts",
	"min_payments_total":       "Σ minimum monthly payments across non-archived liabilities",
	"interest_drag_monthly":    "Σ per-debt monthly interest cost (balance × APR/100 ÷ 12)",
	"idle_cash":                "liquid cash beyond this month's bills, goal set-asides and what you want to keep",
	"idle_cash_forgone_annual": "idle_cash × the user's benchmark APR (yearly forgone yield)",
	"idle_cash_benchmark":      "the user-entered benchmark yield the forgone figure uses",
	"transactions":             "count of transactions",
	"members":                  "count of members",
	"budgets":                  "count of budgets",
	"goals":                    "count of goals",
	"tasks":                    "count of tasks",

	"days_left":               "whole days remaining in the active period",
	"remaining_discretionary": "Σ money left across budgets this period (limit − spent, floored at 0)",
}

// Explain returns how name is derived, given the computed vars and the molecule
// set (empty → defaults). It traces a molecule to the atoms it reads, so any
// figure on screen can be audited down to its indivisible inputs.
func Explain(name string, vars map[string]float64, molecules []domain.Molecule) (Derivation, bool) {
	if len(molecules) == 0 {
		molecules = DefaultMolecules()
	}
	for _, m := range molecules {
		if m.Name != name {
			continue
		}
		d := Derivation{Name: name, Kind: "molecule", Formula: m.Formula, Source: m.Doc, Value: vars[name], Inputs: map[string]float64{}}
		if refs, err := formula.References(m.Formula); err == nil {
			for _, r := range refs {
				if v, ok := vars[r]; ok {
					d.Inputs[r] = v
				}
			}
		}
		return d, true
	}
	if src, ok := atomSources[name]; ok {
		return Derivation{Name: name, Kind: "atom", Source: src, Value: vars[name]}, true
	}
	if _, ok := vars[name]; ok {
		return Derivation{Name: name, Kind: "custom", Source: "custom field sum", Value: vars[name]}, true
	}
	return Derivation{}, false
}
