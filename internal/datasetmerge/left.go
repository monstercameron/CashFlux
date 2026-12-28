// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/roundups"
)

// Setting names something that people of the source chose and that the target does not take over.
type Setting string

// These work by themselves or offer something every month, so with them something stops.
const (
	MonthlyRoundUp   Setting = "monthlyRoundUp"
	MonthlySpare     Setting = "monthlySpareMoney"
	GoalRoundUps     Setting = "goalRoundUps"
	BudgetLeftovers  Setting = "budgetLeftovers"
	UntouchedAccount Setting = "accountsLeftAlone"
)

// These only say how the app counts, shows or reminds.
const (
	WeekStart     Setting = "weekStart"
	Payday        Setting = "payday"
	DateStyle     Setting = "dateStyle"
	Reminders     Setting = "reminders"
	BudgetMethod  Setting = "budgetMethod"
	BudgetIncome  Setting = "budgetIncome"
	ExchangeRates Setting = "exchangeRates"
	UsualAccount  Setting = "usualAccount"
	Allocation    Setting = "allocation"
	DebtPlan      Setting = "debtPlan"
	Planning      Setting = "planning"
	Taxes         Setting = "taxes"
	Answers       Setting = "answers"
	Saved         Setting = "savedViews"
	Look          Setting = "look"
	Assistant     Setting = "assistant"
)

// Settings are all of them, in the order in which Report.NotTaken lists them.
var Settings = []Setting{MonthlyRoundUp, MonthlySpare, GoalRoundUps, BudgetLeftovers, UntouchedAccount, WeekStart, Payday, DateStyle,
	Reminders, BudgetMethod, BudgetIncome, ExchangeRates, UsualAccount, Allocation, DebtPlan, Planning, Taxes, Answers, Saved, Look, Assistant}

// chosen says which setting a named value belongs to, by the start of its name. Those that need a closer look than whether the
// two are the same are in notTaken: the preferences, and the rules of goals and budgets.
var chosen = map[string]Setting{
	"cashflux:standing-instructions": UntouchedAccount,

	"cashflux:notify:ruleconfig": Reminders, "cashflux:notify:routes": Reminders, "cashflux:backupCadence": Reminders,

	"cashflux:allocate:": Allocation, "cashflux:debt:config": DebtPlan,

	"cashflux:keep": Planning, "cashflux:bills:smartconfig": Planning, "cashflux:planning:config": Planning,
	"cashflux:retirement-plan": Planning, "cashflux:inflation-pct": Planning, "cashflux:rebalance-targets": Planning,
	"cashflux:benchmark-series": Planning, "cashflux:invest:pools": Planning, "plan.framework": Planning, "plan.q.": Planning,

	"cashflux:taxes": Taxes, "cashflux:tax-plan": Taxes,

	"cashflux:bills:card-declined": Answers, "cashflux:flag-verdicts": Answers, "cashflux:review-resolutions": Answers,
	"cashflux:rulesuggest:dismissed": Answers, "cashflux:tasksuggest:dismissed": Answers, "cashflux:subs:confirmed": Answers,
	"cashflux:subs-detect-prefs": Answers, "cashflux:rhythm-detect-pins": Answers, "cashflux:learn-tally": Answers,
	"cashflux:apart-names:": Answers, "regularSpendOverrides.v1": Answers, "cashflux:import-format:": Answers,
	"cashflux:import-account:": Answers,

	"cashflux:saved-scopes": Saved, "cashflux:saved-txn-views": Saved, "cashflux:saved-reports": Saved, "cashflux:todo-views": Saved,
	"cashflux:report-snapshots": Saved, "cashflux:txntemplates": Saved,

	"cashflux:look": Look, "cashflux:theme": Look, "cashflux:hidden-modules": Look, "cashflux:nav-menu:": Look, "cashflux:wb-cards": Look,
	"cashflux:active-lang": Look, "cashflux:languages": Look,

	"cashflux:chat-system-prompt": Assistant, "cashflux:agent-memory": Assistant, "cashflux:proposal:": Assistant,
}

// leftoverRule is where the rule for what is left in budgets is kept.
const leftoverRule = "cashflux:budgets:sweepconfig"

// notTaken returns the settings of the source that are on or chosen there, and that are not so in the target.
func (j *join) notTaken() []Setting {
	found := map[Setting]bool{}
	j.preferencesLeft(found)
	j.rulesLeft(found)
	own, theirs := j.into.ds.Settings, j.from.ds.Settings
	note(found, BudgetMethod, theirs.BudgetMethodology != "" && budgeting.ParseMethodology(theirs.BudgetMethodology) !=
		budgeting.ParseMethodology(own.BudgetMethodology) || theirs.FlexBudget != 0 && theirs.FlexBudget != own.FlexBudget)
	note(found, UsualAccount, theirs.DefaultAccountID != "" && j.now(kernel.Accounts.Table(), theirs.DefaultAccountID) != own.DefaultAccountID)
	note(found, DebtPlan, theirs.PayoffBaseline != nil && contents(theirs.PayoffBaseline) != contents(own.PayoffBaseline))
	note(found, Reminders, len(theirs.FreshnessOverrides) > 0 && !maps.Equal(theirs.FreshnessOverrides, own.FreshnessOverrides))
	note(found, Assistant, theirs.AISpendCapUSD != 0 && theirs.AISpendCapUSD != own.AISpendCapUSD)
	if mainOf(own.BaseCurrency) == mainOf(theirs.BaseCurrency) { // else MainCurrency says it
		for code, rate := range theirs.FXRates {
			mine, has := own.FXRates[code]
			note(found, ExchangeRates, has && contents(mine) != contents(rate))
		}
	}
	for _, space := range [][2]map[string]string{{j.into.ds.KV, j.from.ds.KV}, {j.into.ds.SettingsKV, j.from.ds.SettingsKV}} {
		for name, value := range space[1] {
			if setting, ok := settingOf(name); ok {
				note(found, setting, says(value) && !alike(value, space[0][name]))
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(Settings), func(s Setting) bool { return !found[s] })
}

func note(found map[Setting]bool, setting Setting, left bool) {
	found[setting] = found[setting] || left
}

// settingOf returns the setting that a named value belongs to.
func settingOf(name string) (Setting, bool) {
	for start, setting := range chosen {
		if name == start || strings.HasPrefix(name, start) && strings.ContainsAny(start[len(start)-1:], ":.") {
			return setting, true
		}
	}
	return "", false
}

// preferencesLeft compares what the two chose in their preferences. What nobody chose counts as what the app starts with.
func (j *join) preferencesLeft(found map[Setting]bool) {
	own, theirs := preferences(j.into), preferences(j.from)
	note(found, WeekStart, own.WeekStart != theirs.WeekStart)
	note(found, DateStyle, own.DateStyle != theirs.DateStyle)
	note(found, Payday, theirs.PayCycleAnchor != "" && own.PayCycleAnchor != theirs.PayCycleAnchor)
	note(found, Planning, theirs.IdleCashBenchmarkAPR != 0 && own.IdleCashBenchmarkAPR != theirs.IdleCashBenchmarkAPR)
	note(found, Assistant, theirs.AIDisabled && !own.AIDisabled)
	income := func(p prefs.Prefs, now func(string) string) []any {
		var categories []string
		for _, id := range p.BudgetIncomeCategoryIDs {
			categories = append(categories, now(id))
		}
		slices.Sort(categories)
		return []any{p.MonthlyIncomeMinor, p.BudgetIncomeMode, p.BudgetPaycheckMinMinor, p.BudgetIncomeAvgMonths, categories, p.BudgetRolloverLeftover}
	}
	mine := income(own, func(id string) string { return id })
	other := income(theirs, func(id string) string { return j.now(kernel.Categories.Table(), id) })
	never := income(prefs.Prefs{}, nil)
	note(found, BudgetIncome, !reflect.DeepEqual(other, never) && !reflect.DeepEqual(other, mine))

	account := func(id string) string { return j.now(kernel.Accounts.Table(), id) }
	if theirs.SweepEnabled && j.has(kernel.Accounts.Table(), theirs.SweepFromAccountID) && j.has(kernel.Accounts.Table(), theirs.SweepToAccountID) {
		note(found, MonthlySpare, !own.SweepEnabled || own.SweepFromAccountID != account(theirs.SweepFromAccountID) ||
			own.SweepToAccountID != account(theirs.SweepToAccountID) || own.SweepBufferMinor != theirs.SweepBufferMinor)
	}
	// While the rule on Goals is on as well, the monthly one rests, and nothing stops with it.
	if theirs.RoundUpEnabled && !goalRule(j.from).Enabled && j.has(kernel.Accounts.Table(), theirs.RoundUpFromAccountID) && j.has(kernel.Accounts.Table(), theirs.RoundUpToAccountID) {
		note(found, MonthlyRoundUp, !own.RoundUpEnabled || own.RoundUpFromAccountID != account(theirs.RoundUpFromAccountID) ||
			own.RoundUpToAccountID != account(theirs.RoundUpToAccountID) || own.RoundUpGranularityMinor != theirs.RoundUpGranularityMinor)
	}
}

// rulesLeft compares the rules that collect money for a goal.
func (j *join) rulesLeft(found map[Setting]bool) {
	if own, theirs := goalRule(j.into), goalRule(j.from); theirs.Enabled && j.has(kernel.Goals.Table(), theirs.TargetGoalID) {
		note(found, GoalRoundUps, !own.Enabled || own.TargetGoalID != j.now(kernel.Goals.Table(), theirs.TargetGoalID) ||
			!j.sameRecords(kernel.Accounts.Table(), own.AccountIDs, theirs.AccountIDs))
	}
	if own, theirs := leftovers(j.into), leftovers(j.from); theirs.Enabled && len(theirs.BudgetIDs) > 0 && j.has(kernel.Goals.Table(), theirs.TargetGoalID) {
		note(found, BudgetLeftovers, !own.Enabled || own.TargetGoalID != j.now(kernel.Goals.Table(), theirs.TargetGoalID) ||
			!j.sameRecords(kernel.Budgets.Table(), own.BudgetIDs, theirs.BudgetIDs))
	}
}

// has reports whether the source has a record. A rule about one that is gone does nothing there.
func (j *join) has(table, id string) bool {
	return j.nodes[key{table, id}] != nil
}

func (j *join) sameRecords(table string, own, theirs []string) bool {
	mine, now := slices.Sorted(slices.Values(own)), make([]string, len(theirs))
	for i, id := range theirs {
		now[i] = j.now(table, id)
	}
	slices.Sort(now)
	return slices.Equal(mine, now)
}

// What cannot be read counts as nothing: the page that reads it says so in the source.

func preferences(h *household) prefs.Prefs {
	var p prefs.Prefs
	_ = json.Unmarshal([]byte(h.ds.SettingsKV[prefs.StorageKey]), &p)
	return p.Normalize()
}

func goalRule(h *household) roundups.Rule {
	rule, _ := roundups.ParseRule(h.ds.KV[roundups.RuleKey])
	return rule
}

func leftovers(h *household) budgeting.SweepConfig {
	var rule budgeting.SweepConfig
	_ = json.Unmarshal([]byte(h.ds.KV[leftoverRule]), &rule)
	return rule
}

// says reports whether a stored value says anything.
func says(value string) bool {
	return !slices.Contains([]string{"", "{}", "[]", "null", `""`}, strings.TrimSpace(value))
}

// alike reports whether two stored values have the same contents, however they were written.
func alike(a, b string) bool {
	var one, other any
	if a == b || decode([]byte(a), &one) != nil || decode([]byte(b), &other) != nil {
		return a == b
	}
	return contents(one) == contents(other)
}
