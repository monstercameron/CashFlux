// SPDX-License-Identifier: MIT

// Package engineenv builds the "app engine variable surface": the named numeric
// figures a sandboxed formula can reference. It is built compositionally from two
// layers so every figure is auditable:
//
//   - ATOMS are indivisible: a pure reduction over the fundamental data
//     (transactions, accounts, bills/recurring, goals) — e.g. "assets" is the sum
//     of FX-converted asset-account balances. An atom can't be expressed as a
//     formula over other variables; it's a leaf, computed in Go.
//   - MOLECULES are compound: defined as a FORMULA over atoms (and earlier
//     molecules) — e.g. net_worth = "assets - liabilities". Their derivation is
//     data, not code, so a figure can be traced down to its atoms (see Explain).
//     Built-ins are seeded by DefaultMolecules; overrides/additions are passed in
//     via Data.Molecules (persisted in the dataset).
//
// Pure Go, no syscall/js — unit-tested natively. The wasm layer gathers the Data
// (pre-scoped, with the active period window and the persisted molecule set).
package engineenv

import (
	"cmp"
	"errors"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountflow"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/billsched"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	recurringview "github.com/monstercameron/CashFlux/internal/budgetview/recurring"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/emergencyfund"
	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/idlecash"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/planning"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/CashFlux/internal/runway"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// Data is everything Vars needs. It is the raw dataset slices (pre-scoped by the
// caller) plus the FX rate table, the reference time, the active period window,
// the custom-field definitions, and the molecule set (empty → DefaultMolecules).
type Data struct {
	// Ledger is the immutable scope-local refund-netted budget read model.
	Ledger       budgeting.NettedLedger
	Accounts     []domain.Account
	Transactions []domain.Transaction
	Members      []domain.Member
	Budgets      []domain.Budget
	Goals        []domain.Goal
	Tasks        []domain.Task
	Recurring    []domain.Recurring
	// Earmarks are the transfers that somebody decided on and has not made. They leave safe_to_spend.
	Earmarks []domain.Earmark
	// Keep is the cash that the household wants to have at all times. It leaves safe_to_spend.
	Keep money.Money
	// Settled knows which bills are dealt with, so that bills_due and safe_to_spend leave them out.
	// Without it none is.
	Settled bills.Settled
	// Dealt knows only which due dates were marked as paid, matched, or booked in Bills, without
	// counting late debt payments. Credit payment timing uses this rather than Settled.
	Dealt bills.Settled
	// Refunds are the ids of entries somebody linked to a purchase as its refund.
	Refunds map[string]bool
	// Rest knows what is left of a bill that was paid in part. Without it each counts in full.
	Rest bills.Rest
	// Behind knows the payments of debts that were due and are open. Without it there are none.
	Behind bills.Behind
	// Categories are the household's category tree — needed by variables that
	// evaluate budgets with sub-category rollup (the health_* factor atoms).
	Categories  []domain.Category
	Rates       currency.Rates
	Now         time.Time
	PeriodStart time.Time
	PeriodEnd   time.Time
	WeekStart   time.Weekday // week anchor for per-budget period windows (default Sunday)
	// PayCycleAnchor, PoolRollover and HouseholdMethod are the household's budget settings, so that a budget here is
	// judged as on the budgets page.
	PayCycleAnchor  time.Time
	PoolRollover    bool
	HouseholdMethod budgeting.Methodology
	CustomDefs      []customfields.Def
	Molecules       []domain.Molecule
	// Pools are user-defined groups of accounts (see the investments page); each becomes a
	// pool_<slug>_value engine variable so a group's combined value is usable in formulas.
	Pools []PoolDef
	// Groups are the user-defined /accounts groupings (AC1); each becomes a
	// group_<slug>_total engine variable carrying the group's net subtotal (assets
	// positive, liabilities negative), so a grouping like "Retirement" is
	// formula/widget-addressable by name.
	Groups []AccountGroupDef
	// Alloc holds the persisted allocate-page plan (amount to put to work + split controls),
	// surfaced as the alloc_* engine variables so a plan figure is usable in formulas/widgets.
	Alloc AllocData
	// Plans are the user's saved what-if scenarios (the planning page); each becomes
	// plan_<slug>_end / _monthly / _runway engine variables so a scenario's projection is
	// usable in a formula or dashboard widget.
	Plans []domain.Plan
	// Planning holds the persisted planning-page policy (runway buffer/horizon, forecast
	// horizon), surfaced as the runway_* / forecast_horizon variables.
	Planning PlanningData
	// BillsSmart holds the smart-bill-schedule inputs (paydays + expected income per
	// payday + the keep floor, from prefs + BillsSmartConfig), surfaced as the
	// bills_* schedule variables via the billsched optimizer.
	BillsSmart BillsSmartData
	// Smart holds the Smart layer's enabled-feature counts (from the persisted
	// Smart settings), surfaced as the smart_* variables.
	Smart SmartCounts
	// Events are the user's spending events with their transaction membership (from
	// the persisted events + event-member links), each surfaced as
	// event_<slug>_{total,spend,count} variables so an event is formula/widget-
	// addressable like a pool or goal (TX10).
	Events []EventDef
	// IdleBenchmarkAPRPercent is the user-entered annual yield the idle-cash figure
	// compares against (AC15) — a setting, never a live feed. Zero disables the
	// idle_cash_forgone_annual atom (nothing to compare to).
	IdleBenchmarkAPRPercent float64
}

func (d Data) budgetLedger() budgeting.NettedLedger {
	if d.Ledger != nil {
		return d.Ledger
	}
	return budgeting.NewNettedLedger(d.Transactions)
}

// balances returns what each account holds at the end of today.
func (d Data) balances() (map[string]money.Money, error) {
	if d.Now.IsZero() {
		return ledger.Balances(d.Accounts, d.Transactions)
	}
	return ledger.BalancesThrough(d.Accounts, d.Transactions, d.Now)
}

// countedTo returns where a period from start to end stops counting: at its end, and never after today.
// What is entered for a later day is listed and has not happened yet.
func (d Data) countedTo(start, end time.Time) time.Time {
	if d.Now.IsZero() {
		return end
	}
	tomorrow := dateutil.CalendarDayUTC(d.Now).AddDate(0, 0, 1)
	switch {
	case !end.After(tomorrow):
		return end
	case tomorrow.Before(start):
		return start
	default:
		return tomorrow
	}
}

// BillsSmartData is the smart-schedule input the wasm layer feeds in. Empty
// Paydays means "pay cycle not configured" — the variables still exist but the
// smart figures equal the raw ones.
type BillsSmartData struct {
	Paydays         []time.Time
	IncomePerPayday int64
	MinKeepMinor    int64
	// Unavailable means the inputs needed for a trustworthy smart-bills result
	// failed validation or checked financial arithmetic. In that case the
	// derived bills_* variables are omitted rather than reported as zero.
	Unavailable bool
}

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

// PoolDef is a named group of account IDs, passed in from the wasm layer (which holds the
// persisted pool config), so the pure engine can expose a pool's combined value.
type PoolDef struct {
	Name       string
	VarName    string
	AccountIDs []string
}

// AccountGroupDef is a named group of account IDs (an /accounts grouping, AC1),
// passed in from the wasm layer, so the pure engine can expose a group's net
// subtotal as group_<slug>_total. Same shape as PoolDef; separate type so the two
// variable families stay independent.
type AccountGroupDef struct {
	Name       string
	VarName    string
	AccountIDs []string
}

// atomNames lists the indivisible variables computeAtoms produces, in a stable
// order. Each is a reduction over the named fundamental source.
var atomNames = []string{
	"assets",                   // Σ FX-converted balances of non-archived asset accounts
	"liabilities",              // Σ magnitudes of non-archived liability-account balances (positive)
	"liquid_cash",              // Σ balances of non-archived cash-type accounts (checking/debit/savings/cash)
	"income",                   // Σ positive non-transfer transactions in the period
	"expense",                  // Σ |negative non-transfer transactions| in the period (positive)
	"income_count",             // count of income (positive non-transfer) transactions in the period
	"expense_count",            // count of expense (negative non-transfer) transactions in the period
	"bills_due",                // Σ bills to pay from cash until this month's end, late ones included
	"goal_needs",               // Σ prorated monthly goal contributions
	"essential_monthly",        // derived ESSENTIAL month: fixed recurring commitments + trailing essential (non-flex) spend (GL3)
	"aside_in_cash",            // Σ set aside for goals in the accounts of liquid_cash, at most what each holds
	"planned_transfers",        // Σ shared out and still to be transferred out of liquid_cash
	"kept_back",                // what stays of liquid_cash because the household wants an amount at all times
	"earmarked_total",          // Σ virtual goal earmarks across all goals (reserved-in-place, uncommitted)
	"accounts",                 // count of non-archived accounts
	"asset_accounts",           // count of non-archived asset-class accounts
	"liability_accounts",       // count of non-archived liability-class accounts
	"debt_count",               // count of non-archived liability accounts (debts)
	"revolving_balance",        // Σ magnitudes of non-archived credit-card balances (positive)
	"credit_limit_total",       // Σ credit limits of non-archived credit-card accounts
	"min_payments_total",       // Σ minimum monthly payments across non-archived liabilities
	"interest_drag_monthly",    // Σ monthly interest cost to hold every liability at its APR (AC4)
	"idle_cash",                // liquid cash beyond everything safe_to_spend takes off (AC15)
	"cash_runway_days",         // how long liquid cash lasts at the TRAILING burn (LF-6)
	"idle_cash_forgone_annual", // yearly yield left on the table on idle_cash at the benchmark (AC15)
	"idle_cash_benchmark",      // the user-entered benchmark APR% the forgone figure uses (AC15)
	"transactions",             // count of transactions
	"txns_unreviewed",          // count of unreviewed non-transfer transactions (all time)
	"txns_review_queue",        // count of transactions in the guided Review inbox (uncategorized or #needs-review)
	"members",                  // count of members
	"budgets",                  // count of budgets
	"goals",                    // count of goals
	"tasks",                    // count of tasks

	"days_left",               // whole days remaining in the active period (BG8)
	"remaining_discretionary", // Σ money left across budgets this period (BG8; a safe-to-spend slice)
}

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
		{Name: "safe_to_spend", Formula: "liquid_cash - max(bills_due, 0) - max(aside_in_cash, 0) - max(goal_needs, 0) - max(planned_transfers, 0) - max(kept_back, 0)", Doc: "Liquid cash less this month's bills, less what is set aside for goals in it, less what goals still need this month, less what is still to be transferred, less what you want to keep at all times."},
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

// Names lists the built-in surface: atoms followed by the default molecule names.
// The binding editor shows these (plus CustomFieldNames) so a user knows what they
// can reference.
var Names = func() []string {
	out := append([]string(nil), atomNames...)
	for _, m := range DefaultMolecules() {
		out = append(out, m.Name)
	}
	out = append(out, AllocVarNames...)
	out = append(out, PlanningVarNames...)
	out = append(out, RecurringVarNames...)
	out = append(out, BillsSmartVarNames...)
	return out
}()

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
	atoms := make(map[string]bool, len(out))
	for k := range out {
		atoms[k] = true
	}
	for _, name := range atomNames {
		atoms[name] = true
	}
	// An unavailable budget atom remains reserved. A molecule that normally
	// shadows it must not replace a failed spending calculation with a safe zero.
	for _, base := range BudgetVarBases(d.Budgets) {
		for _, field := range BudgetVarFields {
			atoms[base.Prefix+field] = true
		}
	}
	for _, name := range BillsSmartVarNames {
		atoms[name] = true
	}
	for _, name := range ReportsVarNames {
		atoms[name] = true
	}
	for _, name := range NetWorthVarNames {
		atoms[name] = true
	}
	for _, name := range HealthVarNames {
		atoms[name] = true
	}
	for _, name := range CreditVarNames {
		atoms[name] = true
	}
	for _, name := range RecurringVarNames {
		atoms[name] = true
	}
	for _, base := range RecurringVarBases(d.Recurring) {
		atoms[base.Prefix+"monthly"] = true
		atoms[base.Prefix+"amount"] = true
	}
	for _, base := range AccountVarBases(d.Accounts) {
		for _, field := range AccountVarFields {
			atoms[base.Prefix+field] = true
		}
	}
	for _, base := range DebtVarBases(d.Accounts) {
		for _, field := range DebtVarFields {
			atoms[base.Prefix+field] = true
		}
	}
	for _, base := range GoalVarBases(d.Goals) {
		for _, field := range GoalVarFields {
			atoms[base.Prefix+field] = true
		}
	}
	for _, base := range PlanVarBases(d.Plans) {
		for _, field := range PlanVarFields {
			atoms[base.Prefix+field] = true
		}
	}
	for _, base := range PoolVarBases(d.Pools) {
		for _, field := range PoolVarFields {
			atoms[base.Prefix+field] = true
		}
	}
	for _, base := range GroupVarBases(d.Groups) {
		for _, field := range GroupVarFields {
			atoms[base.Prefix+field] = true
		}
	}
	for _, base := range EventVarBases(d.Events) {
		for _, field := range EventVarFields {
			atoms[base.Prefix+field] = true
		}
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
				if t {
					out[m.Name] = 1
				} else {
					out[m.Name] = 0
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

// computeAtoms reduces the fundamental data to the indivisible atoms.
func computeAtoms(d Data) map[string]float64 {
	if d.Ledger == nil {
		d.Ledger = d.budgetLedger()
	}
	base := cmp.Or(d.Rates.Base, "USD")
	major := func(minor int64) float64 { return d.Rates.TwoDecimals.Major(minor, base) }
	out := Atoms(d)
	addBudgetVars(out, d, major)
	addRemainingDiscretionary(out, d, major)
	addHealthVars(out, d)
	return out
}

// recordAtoms works out the atoms that Atoms returns.
func recordAtoms(d Data) map[string]float64 {
	base := d.Rates.Base
	if base == "" {
		base = "USD"
	}
	checkedRates := d.Rates
	checkedRates.Base = base
	major := func(amount int64) float64 { return d.Rates.TwoDecimals.Major(amount, base) }

	// Every account's balance (and cleared balance) in ONE pass over the
	// transactions — the shared input for the net-worth, liquid, revolving,
	// per-account, per-debt, pool, health, and credit variables below, each of
	// which used to re-scan the full ledger per account.
	bals, balancesErr := d.balances()
	if balancesErr != nil {
		slog.Warn("engineenv: one or more account balances are unavailable", "err", balancesErr)
	}
	clearedBals, clearedBalancesErr := ledger.ClearedBalances(d.Accounts, d.Transactions)
	if clearedBalancesErr != nil {
		slog.Warn("engineenv: one or more cleared account balances are unavailable", "err", clearedBalancesErr)
	}

	// Assets/liabilities: explaining variant excludes missing-FX accounts gracefully.
	nw, netWorthErr := ledger.NetWorthFromBalances(d.Accounts, bals, d.Rates)
	if balancesErr != nil {
		netWorthErr = errors.Join(netWorthErr, balancesErr)
	}
	if netWorthErr != nil {
		slog.Warn("engineenv: net-worth totals are unavailable", "err", netWorthErr)
	}

	// Income/expense over the active period (falls back to the calendar month).
	start, end := d.PeriodStart, d.PeriodEnd
	if start.IsZero() || end.IsZero() {
		start, end = dateutil.MonthRange(d.Now)
	}
	counted := d.countedTo(start, end)
	income, expense, periodTotalsErr := ledger.PeriodTotals(d.Transactions, start, counted, d.Rates)
	if periodTotalsErr != nil {
		slog.Warn("engineenv: period income and expense are unavailable", "err", periodTotalsErr)
	}

	// Period transaction counts (by sign), for "N deposits / N transactions" labels.
	incCount, expCount := 0, 0
	for _, t := range d.Transactions {
		if !t.CountsInReports() || !dateutil.InRange(t.Date, start, counted) {
			continue
		}
		switch {
		case t.IsIncome():
			incCount++
		case t.IsExpense():
			expCount++
		}
	}

	// Safe-to-spend atoms — fundamental, FX-converted to base. Bills/goals are a
	// this-calendar-month commitment, independent of the dashboard's period.
	// Computed once (from the shared balance map) and threaded into
	// addBillsSmartVars/addReportsVars below.
	household := safespend.Household{
		Accounts: d.Accounts, Transactions: d.Transactions, Recurring: d.Recurring, Settled: d.Settled, Rest: d.Rest, Behind: d.Behind,
		Goals: d.Goals, Earmarks: d.Earmarks, Keep: d.Keep, Rates: checkedRates, Today: d.Now, Balances: bals,
	}
	spendable := spendableOf(household, balancesErr)
	liquid, liquidErr := money.New(spendable.cash, base), spendable.cashErr
	billsDue, billCommitmentErr := spendable.bills, spendable.billsErr
	goalNeeds, goalNeedsErr := spendable.goals, spendable.goalsErr
	if billCommitmentErr != nil {
		d.BillsSmart.Unavailable = true
	}
	// LF-6: how long the liquid balance lasts at the current burn.
	//
	// The burn is a TRAILING three-month average, deliberately NOT the selected
	// period's expense. A period-based burn makes the runway swing wildly with the
	// calendar — on the 2nd of a month, spending so far is tiny and the runway
	// reads as years — which is exactly the number a household would act on and be
	// wrong about. Three months smooths a quarterly bill without burying a real
	// change in habit.
	//
	// Zero when there is no answer (no burn, or an overdrawn balance). The
	// variable surface has no "unknown", so the molecules and widgets that read it
	// must treat 0 as "not applicable" rather than "no runway" — which is why the
	// catalog entry says so in its doc.
	runwayDaysAtBurn := 0.0
	if liquidErr == nil {
		_, burn := cashflow.TrailingMonthly(d.budgetLedger(), d.Rates, base, d.Now, 3)
		if days, ok := runway.DaysAtBurn(liquid.Amount, burn); ok {
			runwayDaysAtBurn = float64(days)
		}
	}

	// idle-cash figure (AC15): liquid cash beyond everything that safe_to_spend takes off, priced at the
	// user's benchmark yield, so the two figures reconcile.
	var idle idlecash.Result
	idleErr := spendable.allErr
	if idleErr == nil {
		idle = idlecash.Evaluate(idlecash.Inputs{
			LiquidMinor:         liquid.Amount,
			CommittedMinor:      spendable.committed,
			BenchmarkAPRPercent: d.IdleBenchmarkAPRPercent,
		})
	}
	// earmarked_total: Σ virtual allocations across all goals (base minor units). Money
	// reserved-in-place for goals but NOT moved — the pool a decision layer can subtract
	// from liquid cash to see what's genuinely unspoken-for.
	var earmarkedTotal int64
	var earmarkedErr error
	for _, g := range d.Goals {
		goalEarmarked, err := goals.AllocationTotal(g, checkedRates, base)
		if err == nil {
			earmarkedTotal, err = money.Add(earmarkedTotal, goalEarmarked.Amount)
		}
		if err != nil {
			earmarkedErr = err
			break
		}
	}

	active, assetAccts, liabAccts, debtCount := 0, 0, 0, 0
	var revolvingBal, creditLimitTotal, minPaymentsTotal int64
	var revolvingErr, creditLimitErr, minPaymentsErr error
	for _, a := range d.Accounts {
		if a.Archived {
			continue
		}
		active++
		if a.Class == domain.ClassLiability {
			liabAccts++
			debtCount++
			if converted, err := checkedRates.ToBase(a.MinPayment); err != nil {
				minPaymentsErr = err
			} else if minPaymentsErr == nil {
				minPaymentsTotal, minPaymentsErr = money.Add(minPaymentsTotal, converted.Amount)
			}
			if a.Type == domain.TypeCreditCard {
				if converted, err := checkedRates.ToBase(a.CreditLimit); err != nil {
					creditLimitErr = err
				} else if creditLimitErr == nil {
					creditLimitTotal, creditLimitErr = money.Add(creditLimitTotal, converted.Amount)
				}
				if bal, ok := bals[a.ID]; ok {
					owed, err := owedOn(a, bal)
					if err == nil {
						var converted money.Money
						converted, err = checkedRates.ToBase(owed)
						if err == nil && revolvingErr == nil {
							revolvingBal, err = money.Add(revolvingBal, converted.Amount)
						}
					}
					if err != nil {
						revolvingErr = err
					}
				} else {
					revolvingErr = errors.New("credit card balance unavailable")
				}
			}
		} else {
			assetAccts++
		}
	}

	out := map[string]float64{
		"assets":                   major(nw.Assets.Amount),
		"liabilities":              major(nw.Liabilities.Amount),
		"liquid_cash":              major(liquid.Amount),
		"income":                   major(income.Amount),
		"expense":                  major(expense.Amount),
		"cash_runway_days":         runwayDaysAtBurn,
		"income_count":             float64(incCount),
		"expense_count":            float64(expCount),
		"bills_due":                major(billsDue),
		"goal_needs":               major(goalNeeds),
		"aside_in_cash":            major(spendable.aside),
		"planned_transfers":        major(spendable.planned),
		"kept_back":                major(spendable.kept),
		"essential_monthly":        major(0), // filled below only when all required inputs are known
		"earmarked_total":          major(earmarkedTotal),
		"accounts":                 float64(active),
		"asset_accounts":           float64(assetAccts),
		"liability_accounts":       float64(liabAccts),
		"debt_count":               float64(debtCount),
		"revolving_balance":        major(revolvingBal),
		"credit_limit_total":       major(creditLimitTotal),
		"min_payments_total":       major(minPaymentsTotal),
		"interest_drag_monthly":    0, // accumulated per-debt in addDebtVars (AC4)
		"idle_cash":                major(idle.IdleMinor),
		"idle_cash_forgone_annual": major(idle.ForgoneAnnualMinor),
		"idle_cash_benchmark":      idle.BenchmarkAPRPercent,
		"transactions":             float64(len(d.Transactions)),
		"txns_unreviewed":          float64(unreviewedCount(d.Transactions)),
		"txns_review_queue":        float64(reviewqueue.Count(d.Transactions)),
		"members":                  float64(len(d.Members)),
		"budgets":                  float64(len(d.Budgets)),
		"goals":                    float64(len(d.Goals)),
		"tasks":                    float64(len(d.Tasks)),
	}
	// Failed aggregates are unavailable, not real zeroes. Omitting these names
	// keeps formula evaluation from treating corrupt or unconvertible data as a
	// trustworthy total. Per-account variables still expose every clean fold.
	if netWorthErr != nil {
		delete(out, "assets")
		delete(out, "liabilities")
	}
	if liquidErr != nil {
		delete(out, "liquid_cash")
	}
	if billCommitmentErr != nil {
		delete(out, "bills_due")
	}
	if goalNeedsErr != nil {
		delete(out, "goal_needs")
	}
	if spendable.asideErr != nil {
		delete(out, "aside_in_cash")
	}
	if spendable.plannedErr != nil {
		delete(out, "planned_transfers")
	}
	if earmarkedErr != nil {
		delete(out, "earmarked_total")
	}
	if idleErr != nil {
		delete(out, "kept_back")
		delete(out, "idle_cash")
		delete(out, "idle_cash_forgone_annual")
	}
	if periodTotalsErr != nil {
		delete(out, "income")
		delete(out, "expense")
	}
	if revolvingErr != nil {
		delete(out, "revolving_balance")
	}
	if creditLimitErr != nil {
		delete(out, "credit_limit_total")
	}
	if minPaymentsErr != nil {
		delete(out, "min_payments_total")
	}
	addCustomFieldVars(out, d, start, counted)
	// Today is a day where the person is, and a period ends at midnight UTC: count days on the
	// calendar and not hours, or an evening west of Greenwich loses one.
	out["days_left"] = float64(max(dateutil.DaysBetween(d.Now, end), 0))
	addAccountVars(out, d, major, checkedRates, bals, clearedBals)
	addAccountFlowVars(out, d, major, checkedRates, start, counted)
	addGoalVars(out, d, major, checkedRates)
	addDebtVars(out, d, major, checkedRates, bals)
	addPoolVars(out, d, major, checkedRates, bals)
	addGroupVars(out, d, major, checkedRates, bals)
	addEventVars(out, d, major, checkedRates)
	addAllocVars(out, d, major)
	addPlanningVars(out, d, major)
	addRecurringVars(out, d, major, checkedRates)
	if essential, err := essentialMonthlyChecked(d, checkedRates); err == nil {
		out["essential_monthly"] = major(essential)
	} else {
		delete(out, "essential_monthly")
	}
	addBillsSmartVars(out, d, major, liquid.Amount, liquidErr)
	addReportsVars(out, d, major, liquid.Amount, liquidErr)
	addNetWorthVars(out, d, major, toBaseFunc(d.Rates), bals)
	addCreditVars(out, d, major, toBaseFunc(d.Rates), bals)
	addAssistantVars(out, d, major)
	addSmartVars(out, d)
	return out
}

// addRemainingDiscretionary computes what is still available to spend, the sum of max(0, limit − spent)
// over each budget's own period, in major units of the base currency. The daily_allowance molecule (BG8)
// divides it by days_left. One budget that cannot be worked out leaves no sum to state.
func addRemainingDiscretionary(out map[string]float64, d Data, major func(int64) float64) {
	var remaining int64
	for _, b := range d.Budgets {
		bs, be := budgeting.PeriodRange(b.Period, d.Now, d.WeekStart)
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

// BillsSmartVarNames are the fixed smart-bill-schedule variables addBillsSmartVars
// exposes — the schedule as referenceable figures.
var BillsSmartVarNames = []string{
	"bills_low_raw",          // projected 60-day low under the raw due dates (major units)
	"bills_check_load_raw",   // the heaviest pay period's billed total under raw dates
	"bills_check_load_smart", // …and under the pay-ahead smart schedule
	"bills_even_gain",        // how much lighter the heaviest paycheck gets (raw − smart)
	"bills_paid_ahead",       // payments the plan fronts a pay cycle ahead (CycleAhead moves)
	"bills_suggest_gain",     // the best single biller-side shift's low-point gain
}

// BillsSmartHorizonDays is the smart-schedule planning window: this month plus
// the next, so paying next month's occurrence on one of this month's paydays —
// the whole point of pay-ahead — is representable. Views that page the calendar
// further extend their own horizon; the engine variables use this fixed window.
const BillsSmartHorizonDays = 60

// addBillsSmartVars runs the billsched optimizer over the next 60 days of bill
// OCCURRENCES (every repeat of each liability minimum payment + expense
// recurring in the window, not just each bill's next due) against the
// configured pay cycle, exposing the schedule as engine variables. With no
// paydays configured the raw and smart figures coincide and the gains are 0.
func addBillsSmartVars(out map[string]float64, d Data, major func(int64) float64, liquidMinor int64, liquidErr error) {
	if d.BillsSmart.Unavailable || liquidErr != nil {
		return
	}
	// OccurrencesWithin normalizes scheduled amounts with Abs. Validate its
	// source magnitudes first so MinInt64 cannot overflow before the checked
	// conversion below gets a chance to omit the family.
	if scheduledBillMagnitudeError(d.Accounts, d.Recurring) != nil {
		return
	}
	const horizonDays = BillsSmartHorizonDays
	occurrences := bills.OccurrencesWithin(d.Accounts, d.Recurring, d.Now, d.Now.AddDate(0, 0, horizonDays))
	items := make([]billsched.Item, 0, len(occurrences))
	base := d.Rates.Base
	if base == "" {
		base = "USD"
	}
	for _, b := range occurrences {
		amount, err := b.Amount.AbsChecked()
		if err != nil {
			return
		}
		converted, err := d.Rates.Convert(amount, base)
		if err != nil {
			return
		}
		items = append(items, billsched.Item{
			ID:      b.AccountID + "|" + b.DueDate.Format("2006-01-02") + "|" + b.Name,
			Name:    b.Name,
			Amount:  converted.Amount,
			Due:     b.DueDate,
			Movable: !b.Autopay,
		})
	}
	res, err := billsched.OptimizeChecked(liquidMinor, items, d.BillsSmart.Paydays, d.BillsSmart.IncomePerPayday, d.Now, horizonDays, d.BillsSmart.MinKeepMinor)
	if err != nil {
		return
	}

	maxLoad := func(loads []billsched.PeriodLoad) int64 {
		var m int64
		for _, l := range loads {
			if l.Total > m {
				m = l.Total
			}
		}
		return m
	}
	out["bills_low_raw"] = major(res.Raw.Low)
	out["bills_check_load_raw"] = major(maxLoad(res.Raw.Loads))
	out["bills_check_load_smart"] = major(maxLoad(res.Smart.Loads))
	out["bills_even_gain"] = major(res.EvenGainMinor)
	out["bills_paid_ahead"] = float64(len(res.AheadByID))
	var bestSuggest int64
	if len(res.Suggestions) > 0 {
		bestSuggest = res.Suggestions[0].LowGainMinor
	}
	out["bills_suggest_gain"] = major(bestSuggest)
}

func scheduledBillMagnitudeError(accounts []domain.Account, recurring []domain.Recurring) error {
	for _, a := range accounts {
		if a.Archived || a.Class != domain.ClassLiability || a.DueDayOfMonth <= 0 || a.MinPayment.Amount == 0 {
			continue
		}
		if _, err := a.MinPayment.AbsChecked(); err != nil {
			return err
		}
	}
	for _, r := range recurring {
		if r.Active() && r.Amount.IsNegative() {
			if _, err := r.Amount.AbsChecked(); err != nil {
				return err
			}
		}
	}
	return nil
}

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
	used := map[string]bool{}
	out := make([]RecurringVarBase, 0, len(recs))
	for _, r := range recs {
		slug := budgetVarSlug(r.Label)
		if slug == "" {
			continue
		}
		for n := 1; ; n++ {
			candidate := slug
			if n > 1 {
				candidate = slug + "_" + strconv.Itoa(n)
			}
			if !used[candidate] {
				slug = candidate
				used[candidate] = true
				break
			}
		}
		out = append(out, RecurringVarBase{Recurring: r, Prefix: "recurring_" + slug + "_"})
	}
	return out
}

// RecurringVarSlug exposes the slugging used for per-flow variable names (for UI previews).
func RecurringVarSlug(s string) string { return budgetVarSlug(s) }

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
	var in, outflow int64
	var yearlyIn, yearlyOut int64
	allYearlyIn, allYearlyOut := true, true
	inErr, outErr := error(nil), error(nil)
	active := 0
	for _, r := range d.Recurring {
		if !r.Active() {
			continue // nothing comes in or goes out while it is paused, or after it was cancelled
		}
		active++
		monthVal, yearVal, hasYear, err := recurringWorthBase(r, rates)
		if err != nil {
			if r.Amount.Amount > 0 {
				inErr = err
			} else if r.Amount.Amount < 0 {
				outErr = err
			}
			continue
		}
		if monthVal > 0 || (monthVal == 0 && yearVal > 0) {
			in, err = money.Add(in, monthVal)
			if err != nil {
				inErr = err
			}
			if hasYear && allYearlyIn {
				var yErr error
				yearlyIn, yErr = money.Add(yearlyIn, yearVal)
				if yErr != nil {
					allYearlyIn = false
				}
			} else {
				allYearlyIn = false
			}
		} else if monthVal < 0 || (monthVal == 0 && yearVal < 0) {
			magnitude, negErr := money.Neg(monthVal)
			if negErr != nil {
				outErr = negErr
				continue
			}
			outflow, err = money.Add(outflow, magnitude)
			if err != nil {
				outErr = err
			}
			if hasYear && allYearlyOut {
				yMag, yErr := money.Neg(yearVal)
				if yErr == nil {
					yearlyOut, yErr = money.Add(yearlyOut, yMag)
				}
				if yErr != nil {
					allYearlyOut = false
				}
			} else {
				allYearlyOut = false
			}
		}
	}
	if inErr == nil && allYearlyIn {
		if m, err := money.MulDiv(yearlyIn, 1, 12, money.RoundHalfAwayFromZero); err == nil {
			in = m
		} else {
			inErr = err
		}
	}
	if outErr == nil && allYearlyOut {
		if m, err := money.MulDiv(yearlyOut, 1, 12, money.RoundHalfAwayFromZero); err == nil {
			outflow = m
		} else {
			outErr = err
		}
	}
	if inErr == nil {
		out["recurring_monthly_in"] = major(in)
	}
	if outErr == nil {
		out["recurring_monthly_out"] = major(outflow)
	}
	if inErr == nil && outErr == nil {
		if net, err := money.Sub(in, outflow); err == nil {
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

func checkedToBase(amount int64, from string, rates currency.Rates) (int64, error) {
	base := rates.Base
	if base == "" {
		base = "USD"
		rates.Base = base
	}
	converted, err := rates.Convert(money.New(amount, from), base)
	if err != nil {
		return 0, err
	}
	return converted.Amount, nil
}

// owedOn returns what is owed on a debt with this balance, whichever sign it is stored with. An
// overpaid debt owes nothing.
func owedOn(a domain.Account, balance money.Money) (money.Money, error) {
	if a.InflowSign() > 0 {
		var err error
		if balance, err = balance.NegChecked(); err != nil {
			return money.Money{}, err
		}
	}
	balance.Amount = max(balance.Amount, 0)
	return balance, nil
}

// essentialMonthlyChecked returns the ESSENTIAL month in base-currency minor units (GL3), the honest
// emergency-fund sizing figure. The Goals page, the reports and the SMART-G21 re-suggest show the
// same one.
func essentialMonthlyChecked(d Data, rates currency.Rates) (int64, error) {
	basis, err := emergencyfund.Derive(emergencyfund.Records{
		Recurring: d.Recurring, Categories: d.Categories, Ledger: d.budgetLedger(), Rates: rates, Now: d.Now,
	})
	if err != nil {
		return 0, err
	}
	return basis.EssentialMonthlyMinorChecked()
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
	used := map[string]bool{}
	out := make([]PlanVarBase, 0, len(plans))
	for _, p := range plans {
		slug := budgetVarSlug(p.Name)
		if slug == "" {
			continue
		}
		for n := 1; ; n++ {
			candidate := slug
			if n > 1 {
				candidate = slug + "_" + strconv.Itoa(n)
			}
			if !used[candidate] {
				slug = candidate
				used[candidate] = true
				break
			}
		}
		out = append(out, PlanVarBase{Plan: p, Prefix: "plan_" + slug + "_"})
	}
	return out
}

// PlanVarSlug exposes the slugging used for per-plan variable names (for UI previews).
func PlanVarSlug(s string) string { return budgetVarSlug(s) }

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
			if r, ok := a.RateAPR(); (ok && r > 0) || debtWithGoal[a.ID] {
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

// addGoalVars exposes each goal as its own named variables, so a formula or widget can
// reference a specific goal — e.g. goal_emergency_remaining. Each goal contributes,
// keyed by a slug of its name (or explicit VarName):
//
//   - goal_<slug>_target      the goal's target amount (major units, base currency)
//   - goal_<slug>_saved       the amount saved so far
//   - goal_<slug>_remaining   target − saved (0 when reached)
//   - goal_<slug>_percent     saved ÷ target × 100 (financial money %; 0 when target is 0)
//   - goal_<slug>_progress    KIND-AWARE percent complete (money %, to-do %, milestone 0/100,
//     or habit check-in %) — the right progress figure whatever the goal kind
//   - goal_<slug>_tasks_done  number of the goal's linked to-dos that are done
//   - goal_<slug>_tasks_total number of to-dos linked to the goal (all kinds)
//   - goal_<slug>_done        1 when the goal has reached its objective, else 0
//   - goal_<slug>_streak      current habit check-in streak (0 for non-habit goals)
//   - goal_<slug>_earmarked   virtually reserved toward the goal (no txn posted)
//   - goal_<slug>_coverage    saved + earmarked (committed plus reserved-in-place)
//   - goal_<slug>_covered_pct coverage ÷ target × 100 (0 when target is 0)
//
// Money amounts are FX-converted to the base currency. Name collisions are disambiguated
// with a numeric suffix in stable goal order; archived goals still expose their variables.
func addGoalVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates) {
	taskIndex := goals.BuildTaskIndex(d.Tasks)
	for _, base := range GoalVarBases(d.Goals) {
		g := base.Goal
		prefix := base.Prefix
		tasks := taskIndex[g.ID]
		evaluation := goals.EvaluateGoal(g, tasks, rates, d.Now)
		progress := evaluation.Progress

		// The task counts are literal linked-to-do counts for every goal kind;
		// progress.Done/Total instead means check-ins or a milestone step where
		// appropriate.
		out[prefix+"tasks_done"] = float64(tasks.Done)
		out[prefix+"tasks_total"] = float64(tasks.Total)
		out[prefix+"streak"] = float64(progress.Streak)

		// Preserve nonfinancial progress even when any unrelated money fields are
		// unavailable. Financial progress and completion include money set aside in
		// accounts and are available only when EvaluateGoal can convert both saved
		// money and allocations into the target currency.
		progressKnown := !g.IsFinancial() || evaluation.Err == nil
		if progressKnown {
			if g.IsFinancial() {
				out[prefix+"progress"] = float64(evaluation.Coverage.CoveragePercent)
			} else {
				out[prefix+"progress"] = float64(progress.Percent)
			}
			if evaluation.Complete {
				out[prefix+"done"] = 1
			} else {
				out[prefix+"done"] = 0
			}
		}

		targetMinor, targetErr := checkedGoalAmountToBase(g.TargetAmount, rates)
		if targetErr == nil {
			out[prefix+"target"] = major(targetMinor)
		}
		savedAmount := g.CurrentAmount
		if savedAmount.Amount == 0 && savedAmount.Currency == "" {
			savedAmount.Currency = g.TargetAmount.Currency
		}
		savedMinor, savedErr := checkedGoalAmountToBase(savedAmount, rates)
		if savedErr == nil {
			out[prefix+"saved"] = major(savedMinor)
		}
		if targetErr == nil && savedErr == nil {
			if remaining, err := money.Sub(targetMinor, savedMinor); err == nil {
				out[prefix+"remaining"] = major(max(remaining, 0))
			}
			if targetMinor != 0 {
				out[prefix+"percent"] = major(savedMinor) / major(targetMinor) * 100
			} else {
				out[prefix+"percent"] = 0
			}
		}

		allocations, allocationErr := goals.AllocationTotal(g, rates, g.TargetAmount.Currency)
		var earmarkedMinor int64
		if allocationErr == nil {
			earmarkedMinor, allocationErr = checkedGoalAmountToBase(allocations, rates)
		}
		if allocationErr == nil {
			out[prefix+"earmarked"] = major(earmarkedMinor)
		}
		if savedErr == nil && allocationErr == nil {
			if coverageMinor, err := money.Add(savedMinor, earmarkedMinor); err == nil {
				out[prefix+"coverage"] = major(coverageMinor)
				if targetErr == nil {
					if targetMinor != 0 {
						out[prefix+"covered_pct"] = major(coverageMinor) / major(targetMinor) * 100
					} else {
						out[prefix+"covered_pct"] = 0
					}
				}
			}
		}
	}
}

func checkedGoalAmountToBase(amount money.Money, rates currency.Rates) (int64, error) {
	if amount.Amount == 0 && amount.Currency == "" {
		return 0, nil
	}
	return checkedToBase(amount.Amount, amount.Currency, rates)
}

// GoalVarFields are the per-goal metric suffixes exposed on the surface. Shared with the
// widget/formula catalog so the picker matches the surface.
var GoalVarFields = []string{"target", "saved", "remaining", "percent", "progress", "tasks_done", "tasks_total", "done", "streak", "earmarked", "coverage", "covered_pct"}

// GoalVarBase pairs a goal with the disambiguated variable prefix its values are keyed
// under ("goal_<slug>_"). Single source of truth for per-goal naming.
type GoalVarBase struct {
	Goal   domain.Goal
	Prefix string // e.g. "goal_emergency_"
}

// GoalVarBases returns one entry per named goal, in stable order, with same-name goals
// disambiguated by a numeric suffix. Goals whose name yields no slug are skipped. An
// explicit VarName wins over the display name (stable across renames).
func GoalVarBases(goals []domain.Goal) []GoalVarBase {
	used := map[string]bool{}
	out := make([]GoalVarBase, 0, len(goals))
	for _, g := range goals {
		src := g.Name
		if g.VarName != "" {
			src = g.VarName
		}
		slug := budgetVarSlug(src)
		if slug == "" {
			continue
		}
		for n := 1; ; n++ {
			candidate := slug
			if n > 1 {
				candidate = slug + "_" + strconv.Itoa(n)
			}
			if !used[candidate] {
				slug = candidate
				used[candidate] = true
				break
			}
		}
		out = append(out, GoalVarBase{Goal: g, Prefix: "goal_" + slug + "_"})
	}
	return out
}

// GoalVarSlug exposes the slugging used for per-goal variable names (for UI previews).
func GoalVarSlug(s string) string { return budgetVarSlug(s) }

// addPoolVars exposes each account pool as a pool_<slug>_value variable: the combined
// current balance of its member accounts (FX-converted to base), so a custom group like
// "Retirement" (401k + Roth IRA) can be referenced by name in any formula or widget.
func addPoolVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates, bals map[string]money.Money) {
	if len(d.Pools) == 0 {
		return
	}
	byID := make(map[string]domain.Account, len(d.Accounts))
	for _, a := range d.Accounts {
		byID[a.ID] = a
	}
	for _, base := range PoolVarBases(d.Pools) {
		var total int64
		known := true
		for _, aid := range base.Pool.AccountIDs {
			a, ok := byID[aid]
			if !ok || a.Archived {
				continue
			}
			bal, ok := bals[a.ID]
			if !ok {
				known = false
				break
			}
			converted, err := checkedToBase(bal.Amount, bal.Currency, rates)
			if err == nil {
				total, err = money.Add(total, converted)
			}
			if err != nil {
				known = false
				break
			}
		}
		if known {
			out[base.Prefix+"value"] = major(total)
		}
	}
}

// PoolVarFields are the per-pool metric suffixes exposed on the surface.
var PoolVarFields = []string{"value"}

// PoolVarBase pairs a pool with the disambiguated variable prefix its values are keyed
// under ("pool_<slug>_"). Single source of truth for per-pool variable naming.
type PoolVarBase struct {
	Pool   PoolDef
	Prefix string // e.g. "pool_retirement_"
}

// PoolVarBases returns one entry per named pool, in stable order, with same-name pools
// disambiguated by a numeric suffix. An explicit VarName wins over the display name.
func PoolVarBases(pools []PoolDef) []PoolVarBase {
	used := map[string]bool{}
	out := make([]PoolVarBase, 0, len(pools))
	for _, p := range pools {
		src := p.Name
		if p.VarName != "" {
			src = p.VarName
		}
		slug := budgetVarSlug(src)
		if slug == "" {
			continue
		}
		for n := 1; ; n++ {
			candidate := slug
			if n > 1 {
				candidate = slug + "_" + strconv.Itoa(n)
			}
			if !used[candidate] {
				slug = candidate
				used[candidate] = true
				break
			}
		}
		out = append(out, PoolVarBase{Pool: p, Prefix: "pool_" + slug + "_"})
	}
	return out
}

// PoolVarSlug exposes the slugging used for per-pool variable names (for UI previews).
func PoolVarSlug(s string) string { return budgetVarSlug(s) }

// addGroupVars exposes each /accounts group as a group_<slug>_total variable: the
// group's NET subtotal in the base currency — member assets add, member
// liabilities subtract (by magnitude) — so a grouping like "Shared" or "Property"
// contributes a single signed figure a formula or widget can reference by name.
// Archived members and unknown IDs are skipped.
func addGroupVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates, bals map[string]money.Money) {
	if len(d.Groups) == 0 {
		return
	}
	byID := make(map[string]domain.Account, len(d.Accounts))
	for _, a := range d.Accounts {
		byID[a.ID] = a
	}
	for _, base := range GroupVarBases(d.Groups) {
		var total int64
		known := true
		for _, aid := range base.Group.AccountIDs {
			a, ok := byID[aid]
			if !ok || a.Archived {
				continue
			}
			bal, ok := bals[a.ID]
			if !ok {
				known = false
				break
			}
			v, err := checkedToBase(bal.Amount, bal.Currency, rates)
			if err != nil {
				known = false
				break
			}
			if a.Class == domain.ClassLiability {
				opposite, err := money.Neg(v)
				if err != nil {
					known = false
					break
				}
				if a.InflowSign() < 0 { // stored as a positive amount owed
					v = opposite
				}
			}
			total, err = money.Add(total, v)
			if err != nil {
				known = false
				break
			}
		}
		if known {
			out[base.Prefix+"total"] = major(total)
		}
	}
}

// GroupVarFields are the per-group metric suffixes exposed on the surface.
var GroupVarFields = []string{"total"}

// GroupVarBase pairs a group with the disambiguated variable prefix its values are
// keyed under ("group_<slug>_"). Single source of truth for per-group naming.
type GroupVarBase struct {
	Group  AccountGroupDef
	Prefix string // e.g. "group_shared_"
}

// GroupVarBases returns one entry per named group, in stable order, with same-name
// groups disambiguated by a numeric suffix. An explicit VarName wins over the name.
func GroupVarBases(groups []AccountGroupDef) []GroupVarBase {
	used := map[string]bool{}
	out := make([]GroupVarBase, 0, len(groups))
	for _, g := range groups {
		src := g.Name
		if g.VarName != "" {
			src = g.VarName
		}
		slug := budgetVarSlug(src)
		if slug == "" {
			continue
		}
		for n := 1; ; n++ {
			candidate := slug
			if n > 1 {
				candidate = slug + "_" + strconv.Itoa(n)
			}
			if !used[candidate] {
				slug = candidate
				used[candidate] = true
				break
			}
		}
		out = append(out, GroupVarBase{Group: g, Prefix: "group_" + slug + "_"})
	}
	return out
}

// GroupVarSlug exposes the slugging used for per-group variable names (for UI previews).
func GroupVarSlug(s string) string { return budgetVarSlug(s) }

// addAccountFlowVars exposes each account's this-period cash flow as
// account_<slug>_in / _out variables (AC9): non-transfer money in and out over the
// active period, FX-converted to the base currency. Transfers are excluded — a move
// between your own accounts is not income or spending — so these answer "which
// account is bleeding?" without a transfer masquerading as a paycheck. Slugging
// matches AccountVarBases so the flow figures share an account's variable family.
func addAccountFlowVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates, start, end time.Time) {
	for _, base := range AccountVarBases(d.Accounts) {
		f, err := accountflow.PeriodFlowChecked(base.Account, d.Transactions, start, end)
		if err != nil {
			continue
		}
		in, err := checkedToBase(f.In.Amount, f.In.Currency, rates)
		if err != nil {
			continue
		}
		outflow, err := checkedToBase(f.Out.Amount, f.Out.Currency, rates)
		if err != nil {
			continue
		}
		out[base.Prefix+"in"] = major(in)
		out[base.Prefix+"out"] = major(outflow)
	}
}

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
func addBudgetVars(out map[string]float64, d Data, major func(int64) float64) {
	for _, base := range BudgetVarBases(d.Budgets) {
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

// BudgetVarFields are the per-budget metric suffixes exposed on the surface, so a
// budget "Groceries" contributes budget_groceries_limit / _spent / _remaining / _over
// / _percent. Shared with the widget/formula catalog so the picker matches the surface.
var BudgetVarFields = []string{"limit", "spent", "remaining", "over", "percent"}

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
	used := map[string]bool{}
	out := make([]BudgetVarBase, 0, len(budgets))
	for _, b := range budgets {
		// An explicit VarName wins over the display name, so a budget's variable handle is
		// stable across renames; both are slugged so the result is always formula-safe.
		src := b.Name
		if b.VarName != "" {
			src = b.VarName
		}
		slug := budgetVarSlug(src)
		if slug == "" {
			continue
		}
		for n := 1; ; n++ {
			candidate := slug
			if n > 1 {
				candidate = slug + "_" + strconv.Itoa(n)
			}
			if !used[candidate] {
				slug = candidate
				used[candidate] = true
				break
			}
		}
		out = append(out, BudgetVarBase{Budget: b, Prefix: "budget_" + slug + "_"})
	}
	return out
}

// BudgetVarSlug exposes the slugging used for per-budget variable names, so the UI can
// preview the handle a name/var-name will produce (must match what the surface resolves).
func BudgetVarSlug(s string) string { return budgetVarSlug(s) }

// addAccountVars exposes each account as its own named variables, so a formula or widget
// can reference a specific account — e.g. account_checking_balance. Each account
// contributes, keyed by a slug of its name (or explicit VarName):
//
//   - account_<slug>_balance   the account's current balance (major units, base currency)
//   - account_<slug>_cleared   the balance counting only cleared transactions
//   - account_<slug>_earmarked how much of this account is reserved toward goals (no txn)
//   - account_<slug>_free      balance minus earmarks — what's not spoken for (≥ 0)
//
// Balances are FX-converted to the base currency (same as net worth) so accounts in
// different currencies compare on one scale. Name collisions are disambiguated with a
// numeric suffix (…_2, …_3) in stable account order.
func addAccountVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates, bals, clearedBals map[string]money.Money) {
	// How much of each account is virtually earmarked toward goals (base minor units),
	// precomputed once so a formula can ask "how much of this account is spoken for?".
	earmarkByAcct := map[string]int64{}
	earmarkErr := map[string]error{}
	knownAccounts := make(map[string]bool, len(d.Accounts))
	for _, a := range d.Accounts {
		knownAccounts[a.ID] = true
	}
	for _, g := range d.Goals {
		for _, al := range g.Allocations {
			if al.AccountID != "" && knownAccounts[al.AccountID] {
				converted, err := checkedToBase(al.Amount.Amount, al.Amount.Currency, rates)
				if err == nil {
					earmarkByAcct[al.AccountID], err = money.Add(earmarkByAcct[al.AccountID], converted)
				}
				if err != nil {
					earmarkErr[al.AccountID] = err
				}
			}
		}
	}
	for _, base := range AccountVarBases(d.Accounts) {
		a := base.Account
		var balBase int64
		balanceKnown := false
		if bal, ok := bals[a.ID]; ok {
			if converted, err := checkedToBase(bal.Amount, bal.Currency, rates); err == nil {
				balBase = converted
				balanceKnown = true
				out[base.Prefix+"balance"] = major(converted)
			}
		}
		if cl, ok := clearedBals[a.ID]; ok {
			if converted, err := checkedToBase(cl.Amount, cl.Currency, rates); err == nil {
				out[base.Prefix+"cleared"] = major(converted)
			}
		}
		earmarkKnown := earmarkErr[a.ID] == nil
		if earmarkKnown {
			earmarked := earmarkByAcct[a.ID]
			out[base.Prefix+"earmarked"] = major(earmarked)
			if balanceKnown {
				if free, err := money.Sub(balBase, earmarked); err == nil {
					out[base.Prefix+"free"] = major(max(free, 0))
				}
				if over, err := money.Sub(earmarked, balBase); err == nil {
					out[base.Prefix+"overearmarked"] = major(max(over, 0))
				}
			}
		}
	}
}

// AccountVarFields are the per-account metric suffixes exposed on the surface. Shared
// with the widget/formula catalog so the picker matches the surface.
var AccountVarFields = []string{"balance", "cleared", "earmarked", "free", "overearmarked", "in", "out"}

// AccountVarBase pairs an account with the disambiguated variable prefix its values are
// keyed under ("account_<slug>_"). Single source of truth for per-account naming —
// both the surface builder and the catalog build from it.
type AccountVarBase struct {
	Account domain.Account
	Prefix  string // e.g. "account_checking_"
}

// AccountVarBases returns one entry per named account, in stable order, with same-name
// accounts disambiguated by a numeric suffix. Accounts whose name yields no slug are
// skipped. An explicit VarName wins over the display name (stable across renames).
func AccountVarBases(accounts []domain.Account) []AccountVarBase {
	used := map[string]bool{}
	out := make([]AccountVarBase, 0, len(accounts))
	for _, a := range accounts {
		src := a.Name
		if a.VarName != "" {
			src = a.VarName
		}
		slug := budgetVarSlug(src)
		if slug == "" {
			continue
		}
		for n := 1; ; n++ {
			candidate := slug
			if n > 1 {
				candidate = slug + "_" + strconv.Itoa(n)
			}
			if !used[candidate] {
				slug = candidate
				used[candidate] = true
				break
			}
		}
		out = append(out, AccountVarBase{Account: a, Prefix: "account_" + slug + "_"})
	}
	return out
}

// AccountVarSlug exposes the slugging used for per-account variable names, so the UI can
// preview the handle a name/var-name will produce (must match what the surface resolves).
func AccountVarSlug(s string) string { return budgetVarSlug(s) }

// addDebtVars exposes each liability (a debt) as its own named variables, so a formula or
// widget can reference a specific debt — e.g. debt_visa_utilization or debt_car_loan_apr.
// Debts are the non-archived liability accounts; each contributes, keyed by a slug of its
// name (or explicit VarName), the debt-specific figures that the generic account_<slug>_*
// surface does not carry (APR, minimum payment, credit limit, utilization):
//
//   - debt_<slug>_balance      the amount currently owed (positive magnitude, base currency)
//   - debt_<slug>_apr          the interest rate as an annual percentage (as-entered, e.g. 19.99)
//   - debt_<slug>_min_payment  the required minimum monthly payment (major units, base currency)
//   - debt_<slug>_limit        the credit limit (major units, base currency; 0 when not a line of credit)
//   - debt_<slug>_available    remaining credit = max(0, limit − balance) (0 when no limit)
//   - debt_<slug>_utilization  balance ÷ limit × 100 (0 when there is no limit)
//
// Money amounts are FX-converted to the base currency so debts in different currencies
// compare on one scale. Name collisions are disambiguated with a numeric suffix in stable
// account order (same scheme as accounts/goals).
func addDebtVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates, bals map[string]money.Money) {
	carryTotal := 0.0
	carryTotalErr := false
	for _, base := range DebtVarBases(d.Accounts) {
		a := base.Account
		balanceMinor, balanceErr := int64(0), error(nil)
		if bal, ok := bals[a.ID]; ok {
			owed, err := owedOn(a, bal)
			if err == nil {
				var converted money.Money
				converted, err = rates.ToBase(owed)
				balanceMinor = converted.Amount
			}
			balanceErr = err
		} else {
			balanceErr = errors.New("debt balance unavailable")
		}
		balance := major(balanceMinor)
		if balanceErr == nil {
			out[base.Prefix+"balance"] = balance
		}
		apr := a.RateAPROrZero()
		out[base.Prefix+"apr"] = apr
		if payment, err := rates.ToBase(a.MinPayment); err == nil {
			out[base.Prefix+"min_payment"] = major(payment.Amount)
		}
		limitMinor := int64(0)
		var limitErr error
		if a.Type == domain.TypeCreditCard {
			var converted money.Money
			converted, limitErr = rates.ToBase(a.CreditLimit)
			limitMinor = converted.Amount
		}
		if limitErr == nil {
			limit := major(limitMinor)
			out[base.Prefix+"limit"] = limit
			if balanceErr == nil {
				availableMinor, err := money.Sub(limitMinor, balanceMinor)
				if err == nil {
					if availableMinor < 0 {
						availableMinor = 0
					}
					out[base.Prefix+"available"] = major(availableMinor)
					if limitMinor > 0 {
						utilization := float64(balanceMinor) / float64(limitMinor) * 100
						if !math.IsInf(utilization, 0) && !math.IsNaN(utilization) {
							out[base.Prefix+"utilization"] = utilization
						}
					} else {
						out[base.Prefix+"utilization"] = 0
					}
				}
			}
		}
		// Carrying cost is meaningful only when both balance and APR are valid.
		carryKnown := false
		if balanceErr == nil && !math.IsNaN(apr) && !math.IsInf(apr, 0) {
			carry := balance * (apr / 100) / 12
			if !math.IsNaN(carry) && !math.IsInf(carry, 0) {
				out[base.Prefix+"carry"] = carry
				if next := carryTotal + carry; !math.IsNaN(next) && !math.IsInf(next, 0) {
					carryTotal = next
					carryKnown = true
				}
			}
		}
		if !carryKnown {
			carryTotalErr = true
		}
		out[base.Prefix+"statement_day"] = float64(a.StatementDay)
		out[base.Prefix+"due_day"] = float64(a.DueDayOfMonth)
	}
	if !carryTotalErr {
		out["interest_drag_monthly"] = carryTotal
	} else {
		delete(out, "interest_drag_monthly")
	}
}

// DebtVarFields are the per-debt metric suffixes exposed on the surface. Shared with the
// widget/formula catalog so the picker matches the surface.
var DebtVarFields = []string{"balance", "apr", "min_payment", "limit", "available", "utilization", "carry", "statement_day", "due_day"}

// DebtVarBase pairs a liability account with the disambiguated variable prefix its values
// are keyed under ("debt_<slug>_"). Single source of truth for per-debt variable naming —
// both the surface builder (addDebtVars) and the discoverability catalog build from it.
type DebtVarBase struct {
	Account domain.Account
	Prefix  string // e.g. "debt_visa_"
}

// DebtVarBases returns one entry per non-archived liability account, in stable order, with
// same-name debts disambiguated by a numeric suffix. Accounts that are archived, not a
// liability, or whose name yields no slug are skipped. An explicit VarName wins over the
// display name (stable across renames).
func DebtVarBases(accounts []domain.Account) []DebtVarBase {
	used := map[string]bool{}
	out := make([]DebtVarBase, 0)
	for _, a := range accounts {
		if a.Archived || a.Class != domain.ClassLiability {
			continue
		}
		src := a.Name
		if a.VarName != "" {
			src = a.VarName
		}
		slug := budgetVarSlug(src)
		if slug == "" {
			continue
		}
		for n := 1; ; n++ {
			candidate := slug
			if n > 1 {
				candidate = slug + "_" + strconv.Itoa(n)
			}
			if !used[candidate] {
				slug = candidate
				used[candidate] = true
				break
			}
		}
		out = append(out, DebtVarBase{Account: a, Prefix: "debt_" + slug + "_"})
	}
	return out
}

// budgetVarSlug turns a budget name into a formula-safe variable segment: lowercase,
// with every run of non-alphanumeric characters collapsed to a single underscore and
// edges trimmed. "Baby & Childcare" → "baby_childcare".
func budgetVarSlug(name string) string {
	var sb strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			sb.WriteRune(r)
			prevUnderscore = false
		default:
			if !prevUnderscore && sb.Len() > 0 {
				sb.WriteByte('_')
				prevUnderscore = true
			}
		}
	}
	return strings.TrimRight(sb.String(), "_")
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

// addCustomFieldVars folds each NUMBER custom field into the surface as
// cf_<entity>_<key>, summed over that entity's collection (NOT scaled — values are
// taken as-is). Transaction fields are period-scoped; account/goal fields exclude
// archived.
func addCustomFieldVars(out map[string]float64, d Data, start, end time.Time) {
	for _, def := range d.CustomDefs {
		if def.Type != customfields.TypeNumber {
			continue
		}
		short := entityTypeShort(def.EntityType)
		if short == "" {
			continue
		}
		name := "cf_" + short + "_" + def.Key
		var total float64
		switch def.EntityType {
		case "transaction":
			for _, t := range d.Transactions {
				if !dateutil.InRange(t.Date, start, end) {
					continue
				}
				if v, ok := numFrom(t.Custom, def.Key); ok {
					total += v
				}
			}
		case "account":
			for _, a := range d.Accounts {
				if a.Archived {
					continue
				}
				if v, ok := numFrom(a.Custom, def.Key); ok {
					total += v
				}
			}
		case "budget":
			for _, b := range d.Budgets {
				if v, ok := numFrom(b.Custom, def.Key); ok {
					total += v
				}
			}
		case "goal":
			for _, g := range d.Goals {
				if g.Archived {
					continue
				}
				if v, ok := numFrom(g.Custom, def.Key); ok {
					total += v
				}
			}
		case "member":
			for _, m := range d.Members {
				if v, ok := numFrom(m.Custom, def.Key); ok {
					total += v
				}
			}
		case "task":
			for _, tk := range d.Tasks {
				if v, ok := numFrom(tk.Custom, def.Key); ok {
					total += v
				}
			}
		default:
			continue
		}
		out[name] = total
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

// Merge returns a new map with over's entries layered on top of base (base is copied
// first, so neither input is mutated). Used to overlay per-budget context vars on the
// global surface for a contextual formula evaluation.
func Merge(base, over map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		out[k] = v
	}
	return out
}

// entityTypeShort maps a custom-field EntityType to the cf_ namespace segment.
func entityTypeShort(entityType string) string {
	switch entityType {
	case "transaction":
		return "txn"
	case "account":
		return "acct"
	case "budget":
		return "budget"
	case "goal":
		return "goal"
	case "member":
		return "member"
	case "task":
		return "task"
	}
	return ""
}

// numFrom reads a numeric value for key from a custom map. Store-loaded JSON
// numbers arrive as float64; ints are accepted too. Non-numeric values are skipped.
func numFrom(custom map[string]any, key string) (float64, bool) {
	v, ok := custom[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// CustomFieldVar returns the engine variable name a numeric custom-field definition
// produces (cf_<entity>_<key>), or "" if the def is not a numeric field the surface
// folds in. Lets callers map a Def back to its metric without re-deriving the scheme.
func CustomFieldVar(def customfields.Def) string {
	if def.Type != customfields.TypeNumber {
		return ""
	}
	short := entityTypeShort(def.EntityType)
	if short == "" {
		return ""
	}
	return "cf_" + short + "_" + def.Key
}

// CustomFieldNames returns the cf_* variable names the given defs produce, in
// definition order — for the binding editor's reference list.
func CustomFieldNames(defs []customfields.Def) []string {
	var out []string
	for _, def := range defs {
		if def.Type != customfields.TypeNumber {
			continue
		}
		if short := entityTypeShort(def.EntityType); short != "" {
			out = append(out, "cf_"+short+"_"+def.Key)
		}
	}
	return out
}

// AtomNames returns the indivisible variable names (the leaves of the surface).
func AtomNames() []string { return append([]string(nil), atomNames...) }

// SortedNames returns the built-in variable names in alphabetical order.
func SortedNames() []string {
	out := append([]string(nil), Names...)
	sort.Strings(out)
	return out
}

// unreviewedCount counts unreviewed non-transfer transactions — the review
// backlog behind the txns_unreviewed atom (used by self-resolving review tasks).
func unreviewedCount(txns []domain.Transaction) int {
	n := 0
	for _, t := range txns {
		if !t.Reviewed && !t.IsTransfer() {
			n++
		}
	}
	return n
}
