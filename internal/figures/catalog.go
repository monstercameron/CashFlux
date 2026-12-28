// SPDX-License-Identifier: MIT

package figures

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/engineenv"
)

// Subject groups figures by what they are about.
type Subject string

// The subjects.
const (
	OfMoney    Subject = "money"
	OfAccounts Subject = "accounts"
	OfBudgets  Subject = "budgets"
	OfGoals    Subject = "goals"
	OfDebts    Subject = "debts"
	OfEvents   Subject = "events"
	OfPlans    Subject = "plans"
	OfPayments Subject = "payments"
	OfFields   Subject = "fields"
	OfOthers   Subject = "other"
)

// About describes a built-in figure.
type About struct {
	Name string
	// Unit is what it counts, and Shown what kind of number it is: AsPercent, InMonths, InDays or
	// empty.
	Unit    Unit
	Shown   string
	Subject Subject
	// Meaning tells which figure it is: its name, or for a figure of one record the kind of record
	// and the field, such as "budget.remaining". Of is then the record's name.
	Meaning, Of string
	// Idle marks a figure that has no meaning with the present method of budgeting: that of a single budget in
	// the flex method, and that of the everyday amount in the others. A formula may name it, it has no value, and
	// nobody is offered it.
	Idle bool
}

// The kinds of numbers that are written with more than the number.
const (
	AsPercent = "percent"
	InMonths  = "months"
	InDays    = "days"
)

// kind is what a figure counts, in one word.
type kind struct {
	unit  Unit
	shown string
}

var (
	amount  = kind{unit: Amount}
	number  = kind{unit: Number}
	percent = kind{unit: Number, shown: AsPercent}
	months  = kind{unit: Number, shown: InMonths}
	days    = kind{unit: Number, shown: InDays}
	yesOrNo = kind{unit: YesNo}
	month   = kind{unit: Month}
	// typed is a number a person typed in a field of their own. Nobody says what it counts, so it
	// takes the unit of what it stands beside, as a number in a formula does.
	typed = kind{unit: Typed}
)

// everyday is the kind of record that the everyday amount of the flex method is.
const everyday = "everyday"

// ThisMonth is the name of the calendar month that figures are about, for sentences like "in {{month}}".
const ThisMonth = "month"

// fixed are the figures that every household has. A test checks that the list is complete.
var fixed = map[Subject]map[string]kind{
	OfMoney: {
		"net_worth": amount, "assets": amount, "liabilities": amount, "liquid_cash": amount,
		"income": amount, "expense": amount, "cashflow_net": amount, "savings_rate": percent,
		"income_count": number, "expense_count": number, "safe_to_spend": amount, "unreserved_cash": amount,
		"essential_monthly": amount, "idle_cash": amount, "idle_cash_forgone_annual": amount,
		"idle_cash_benchmark": percent, "cash_runway_days": days,
		"networth_change": amount, "networth_change_pct": percent, "networth_cash": amount,
		"networth_invested": amount, "networth_property": amount, "networth_other_assets": amount,
		"networth_liquid_pct": percent,
		"report_prev_income":  amount, "report_prev_spend": amount, "report_prev_net": amount,
		"report_income_delta_pct": percent, "report_spend_delta_pct": percent,
		"report_avg_expense": amount, "report_median_expense": amount, "report_no_spend_days": days,
		"report_top_payee_spend": amount, "report_top_payee_pct": percent, "report_burn": amount,
		"report_runway_months": months, "typical_income": amount, "typical_spending": amount, "typical_cost": amount,
		"assistant_spend_mtd": amount, "assistant_spend_prev": amount, "assistant_spend_pace": amount,
		"assistant_spend_pace_delta": amount, "assistant_top_merchant": amount, "assistant_highlights": number,
	},
	OfAccounts: {
		"accounts": number, "asset_accounts": number, "liability_accounts": number, "overdrawn_cash": amount,
	},
	OfBudgets: {
		"budgets": number, "days_left": days, "remaining_discretionary": amount, "daily_allowance": amount,
	},
	OfGoals: {
		"goals": number, "goal_needs": amount, "aside_in_cash": amount, "planned_transfers": amount, "kept_back": amount, "earmarked_total": amount,
	},
	OfDebts: {
		"debt_count": number, "revolving_balance": amount, "credit_limit_total": amount,
		"min_payments_total": amount, "interest_drag_monthly": amount, "credit_utilization": percent,
		"debt_to_asset_pct": percent, "credit_pay_to_30": amount, "credit_pay_to_10": amount,
		"credit_proxy": number, "credit_util_score": number, "credit_util_weight": number,
		"credit_ontime_score": number, "credit_ontime_weight": number, "credit_age_score": number,
		"credit_age_weight": number,
	},
	OfPlans: {
		"alloc_amount": amount, "alloc_reserve": amount, "alloc_max_per": amount, "alloc_allocatable": amount,
		"alloc_reserved_pct": percent, "alloc_destination_count": number,
		"runway_buffer": amount, "runway_days": days, "forecast_horizon": months,
	},
	OfPayments: {
		"bills_due": amount, "recurring_monthly_in": amount, "recurring_monthly_out": amount,
		"recurring_monthly_net": amount, "recurring_count": number, "bills_low_raw": amount,
		"bills_check_load_raw": amount, "bills_check_load_smart": amount, "bills_even_gain": amount,
		"bills_paid_ahead": number, "bills_suggest_gain": amount,
	},
	OfOthers: {
		"transactions": number, "txns_unreviewed": number, "txns_review_queue": number, "members": number,
		"tasks": number, "smart_features_on": number, "smart_free_on": number, "smart_ai_on": number,
		"health_score": number, "health_savings": number, "health_savings_weight": number,
		"health_emergency": number, "health_emergency_weight": number, "health_debt": number,
		"health_debt_weight": number, "health_budget": number, "health_budget_weight": number,
		"health_utilization": number, "health_utilization_weight": number, "health_trend": number,
		"health_trend_weight": number, "health_penalty": number, "health_emergency_months": months,
		"health_obligation_pct": percent, ThisMonth: month,
	},
}

// The fields of the figures that belong to one record.
var (
	accountFields   = map[string]kind{"balance": amount, "cleared": amount, "earmarked": amount, "free": amount, "overearmarked": amount, "in": amount, "out": amount}
	budgetFields    = map[string]kind{"limit": amount, "spent": amount, "remaining": amount, "over": amount, "percent": percent}
	goalFields      = map[string]kind{"target": amount, "saved": amount, "remaining": amount, "percent": percent, "progress": percent, "tasks_done": number, "tasks_total": number, "done": yesOrNo, "streak": number, "earmarked": amount, "coverage": amount, "covered_pct": percent}
	debtFields      = map[string]kind{"balance": amount, "apr": percent, "min_payment": amount, "limit": amount, "available": amount, "utilization": percent, "carry": amount, "statement_day": number, "due_day": number}
	recurringFields = map[string]kind{"monthly": amount, "amount": amount}
	planFields      = map[string]kind{"end": amount, "monthly": amount, "runway": months}
	poolFields      = map[string]kind{"value": amount}
	groupFields     = map[string]kind{"total": amount}
	eventFields     = map[string]kind{"total": amount, "spend": amount, "count": number}
)

// Described returns every built-in figure of a household by name.
func Described(d engineenv.Data) map[string]About {
	out := map[string]About{}
	for _, about := range describe(d) {
		out[about.Name] = about
	}
	return out
}

// describe lists every built-in figure of a household, whether it has a value today or not.
func describe(d engineenv.Data) []About {
	var out []About
	for subject, names := range fixed {
		for name, k := range names {
			out = append(out, About{Name: name, Unit: k.unit, Shown: k.shown, Subject: subject, Meaning: name})
		}
	}
	flex := d.HouseholdMethod == budgeting.MethodFlex
	record := func(subject Subject, kindOfRecord, prefix, of string, fields map[string]kind) {
		for field, k := range fields {
			idle := kindOfRecord == "budget" && flex || kindOfRecord == everyday && !flex
			out = append(out, About{Name: prefix + field, Unit: k.unit, Shown: k.shown, Subject: subject, Meaning: kindOfRecord + "." + field, Of: of, Idle: idle})
		}
	}
	for _, base := range engineenv.AccountVarBases(d.Accounts) {
		record(OfAccounts, "account", base.Prefix, base.Account.Name, accountFields)
	}
	for _, base := range engineenv.GroupVarBases(d.Groups) {
		record(OfAccounts, "group", base.Prefix, base.Group.Name, groupFields)
	}
	for _, base := range engineenv.PoolVarBases(d.Pools) {
		record(OfAccounts, "pool", base.Prefix, base.Pool.Name, poolFields)
	}
	for _, base := range engineenv.BudgetVarBases(d.Budgets) {
		record(OfBudgets, "budget", base.Prefix, base.Budget.Name, budgetFields)
	}
	record(OfBudgets, everyday, engineenv.EverydayVarPrefix, "", budgetFields)
	for _, base := range engineenv.GoalVarBases(d.Goals) {
		record(OfGoals, "goal", base.Prefix, base.Goal.Name, goalFields)
	}
	for _, base := range engineenv.DebtVarBases(d.Accounts) {
		record(OfDebts, "debt", base.Prefix, base.Account.Name, debtFields)
	}
	for _, base := range engineenv.EventVarBases(d.Events) {
		record(OfEvents, "event", base.Prefix, base.Event.Name, eventFields)
	}
	for _, base := range engineenv.PlanVarBases(d.Plans) {
		record(OfPlans, "plan", base.Prefix, base.Plan.Name, planFields)
	}
	for _, base := range engineenv.RecurringVarBases(d.Recurring) {
		record(OfPayments, "recurring", base.Prefix, base.Recurring.Label, recurringFields)
	}
	for _, def := range d.CustomDefs {
		if name := engineenv.CustomFieldVar(def); name != "" {
			out = append(out, About{Name: name, Unit: typed.unit, Subject: OfFields, Meaning: "field." + def.EntityType, Of: def.Label})
		}
	}
	return out
}

// builtIn returns the figures that CashFlux defines with a formula: those everybody knows, and the
// shares, which are worked out from the amounts they are shares of instead of being rounded first.
func builtIn(d engineenv.Data) []Definition {
	var out []Definition
	for _, m := range engineenv.DefaultMolecules() {
		if m.Name != healthScore && m.Name != creditProxy && m.Name != creditUse {
			out = append(out, Definition{Name: m.Name, Formula: m.Formula})
		}
	}
	define := func(name, formula string) { out = append(out, Definition{Name: name, Formula: formula}) }
	share := func(name, part, whole string) { define(name, "safediv("+part+", "+whole+", 0) * 100") }

	define("report_prev_net", "report_prev_income - report_prev_spend")
	share("report_income_delta_pct", "income - report_prev_income", "report_prev_income")
	share("report_spend_delta_pct", "expense - report_prev_spend", "report_prev_spend")
	share("report_top_payee_pct", "report_top_payee_spend", "expense")
	share("networth_liquid_pct", "networth_cash", "(networth_cash + networth_invested + networth_property + networth_other_assets)")
	define("alloc_reserved_pct", "clamp(safediv(alloc_reserve, alloc_amount, 0) * 100, 0, 100)")
	prefixes := []string{engineenv.EverydayVarPrefix}
	for _, base := range engineenv.BudgetVarBases(d.Budgets) {
		prefixes = append(prefixes, base.Prefix)
	}
	for _, prefix := range prefixes {
		define(prefix+"remaining", prefix+"limit - "+prefix+"spent")
		define(prefix+"over", "max("+prefix+"spent - "+prefix+"limit, 0)")
		share(prefix+"percent", prefix+"spent", prefix+"limit")
	}
	for _, base := range engineenv.GoalVarBases(d.Goals) {
		share(base.Prefix+"percent", base.Prefix+"saved", base.Prefix+"target")
		share(base.Prefix+"covered_pct", base.Prefix+"coverage", base.Prefix+"target")
	}
	// A month of interest is a twelfth of a year's.
	var interest []string
	for _, base := range engineenv.DebtVarBases(d.Accounts) {
		share(base.Prefix+"utilization", base.Prefix+"balance", base.Prefix+"limit")
		define(base.Prefix+"carry", base.Prefix+"balance * "+base.Prefix+"apr / 1200")
		interest = append(interest, base.Prefix+"carry")
	}
	if len(interest) > 0 {
		define(interestTotal, "sum("+strings.Join(interest, ", ")+")")
	}
	return out
}

// Figures that are read from another package although they look like a sum.
const (
	healthScore   = "health_score"
	creditProxy   = "credit_proxy"
	creditUse     = "credit_utilization"
	interestTotal = "interest_drag_monthly"
)
