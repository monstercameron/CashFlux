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
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/emergencyfund"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Data is everything Vars needs. It is the raw dataset slices (pre-scoped by the
// caller) plus the FX rate table, the reference time, the active period window,
// the custom-field definitions, and the molecule set (empty → DefaultMolecules).
type Data struct {
	// Ledger is the immutable scope-local refund-netted budget read model.
	Ledger   budgeting.NettedLedger
	Accounts []domain.Account
	// AllAccounts holds every account of the household when Accounts is narrowed to one view. Nil means that
	// Accounts are all. Recurring are always all: which of them belong to the view follows from the accounts.
	AllAccounts  []domain.Account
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
	// Links are the transaction links (such as refund pairs), so event variables count linked
	// refunds the same way Events and Transactions do.
	Links []domain.TxnLink
	// Rest knows what is left of a bill that was paid in part. Without it each counts in full.
	Rest bills.Rest
	// Charges knows what is booked on a debt with a payment, as in safespend.Household.
	Charges func(debt domain.Account, amount money.Money) (repay.Charge, error)
	// Behind knows the payments of debts that were due and are open. Without it there are none.
	Behind bills.Behind
	// Entered are the bills whose payment is entered for a later day; see safespend.Household.
	Entered []bills.Bill
	// Categories are the household's category tree — needed by variables that
	// evaluate budgets with sub-category rollup (the health_* factor atoms).
	Categories   []domain.Category
	PayeeAliases []domain.PayeeAlias
	Rates        currency.Rates
	Now          time.Time
	PeriodStart  time.Time
	PeriodEnd    time.Time
	WeekStart    time.Weekday // week anchor for per-budget period windows (default Sunday)
	// PayCycleAnchor, PoolRollover and HouseholdMethod are the household's budget settings, so that a budget here is
	// judged as on the budgets page.
	PayCycleAnchor  time.Time
	PoolRollover    bool
	HouseholdMethod budgeting.Methodology
	// Everyday is what the flex method allows month by month.
	Everyday budgeting.FlexPlan
	// Given says what every transfer to a debt paid, so that budgets here count each bill once, as on their page.
	Given budgeting.Given
	// Matched says which due date of a bill a payment belongs to, and BudgetBills are the bills with those that somebody
	// removed, which only months that are over have. Both are for budgets alone, and without BudgetBills it is Recurring.
	Matched     bills.Matches
	BudgetBills []domain.Recurring
	CustomDefs  []customfields.Def
	Molecules   []domain.Molecule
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

// household returns all accounts, and which bills belong to the view.
func (d Data) household() ([]domain.Account, bills.View) {
	if d.AllAccounts == nil {
		return d.Accounts, bills.ViewOf(d.Accounts, d.Recurring, nil)
	}
	mine := make(map[string]bool, len(d.Accounts))
	for _, account := range d.Accounts {
		mine[account.ID] = true
	}
	return d.AllAccounts, bills.ViewOf(d.AllAccounts, d.Recurring, func(id string) bool { return mine[id] })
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

// atomNames lists the indivisible variables computeAtoms produces, in a stable
// order. Each is a reduction over the named fundamental source.
var atomNames = []string{
	"assets",                   // Σ FX-converted balances of non-archived asset accounts
	"liabilities",              // Σ magnitudes of non-archived liability-account balances (positive)
	"liquid_cash",              // Σ balances of non-archived cash-type accounts (checking/debit/savings/cash)
	"overdrawn_cash",           // Σ amounts owed on overdrawn cash accounts (positive)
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

func checkedToBase(amount int64, from string, rates currency.Rates) (int64, error) {
	rates.Base = cmp.Or(rates.Base, "USD")
	converted, err := rates.ToBase(money.New(amount, from))
	if err != nil {
		return 0, err
	}
	return converted.Amount, nil
}

// essentialMonthlyChecked returns the ESSENTIAL month in base-currency minor units (GL3), the honest
// emergency-fund sizing figure. The Goals page, the reports and the SMART-G21 re-suggest show the
// same one.
func essentialMonthlyChecked(d Data, rates currency.Rates) (int64, error) {
	household, _ := d.household()
	basis, err := emergencyfund.Derive(emergencyfund.Records{
		Recurring: d.Recurring, Accounts: household, Categories: d.Categories, Ledger: d.budgetLedger(), Rates: rates, Now: d.Now,
	})
	if err != nil {
		return 0, err
	}
	return basis.EssentialMonthlyMinorChecked()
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
