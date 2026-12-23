// SPDX-License-Identifier: MIT

package setup

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settings"
	firststeps "github.com/monstercameron/CashFlux/internal/setup"
)

// The names of what this area stores, in kernel.Values.
const (
	keySample    = "cashflux:sampleActive"
	keyConfirmed = firststeps.CurrencyChosenKey
	keyWeek      = firststeps.WeekChosenKey
	keySkipped   = "cashflux:setup:skipped"
	set          = firststeps.Chosen
)

// The member of a new household, before anybody has said who they are.
const (
	presetID   = "m-you"
	presetName = "You"
)

func unnamed(m domain.Member) bool { return m.ID == presetID && m.Name == presetName }

// facts are what the steps are judged by.
type facts struct {
	settings settings.Settings
	prefs    prefs.Prefs
	sample   bool
	limits   notify.RuleConfig
	// confirmed and week are set when it is on record that somebody chose the currency and the first day
	// of the week. fixed is set when something is counted in the currency.
	confirmed, week, fixed bool
	skipped                []Step
	accounts               []domain.Account
	recurring              []domain.Recurring
	members                []domain.Member
	// records is how many records of each kind there are, by table.
	records map[string]int
}

func read(r kernel.Reader) (facts, error) {
	var f facts
	var err error
	if f.settings, err = kernel.Settings(r); err != nil {
		return f, err
	}
	if f.prefs, err = kernelread.Preferences(r); err != nil {
		return f, err
	}
	values := make(map[string]string)
	for _, name := range []string{keySample, keyConfirmed, keyWeek, keySkipped} {
		if values[name], _, err = kernel.Value(r, kernel.Values, name); err != nil {
			return f, err
		}
	}
	f.sample, f.confirmed, f.week = values[keySample] == set, values[keyConfirmed] == set, values[keyWeek] == set
	rules, _, err := kernel.Value(r, kernel.SettingValues, notify.RuleConfigKey())
	if err != nil {
		return f, err
	}
	f.limits = notify.UnmarshalRuleConfig(rules)
	for name := range strings.SplitSeq(values[keySkipped], ",") {
		if step := Step(name); slices.Contains(steps, step) {
			f.skipped = append(f.skipped, step)
		}
	}
	f.records = make(map[string]int, len(household))
	for _, kind := range household {
		ids, err := kind.ids(r)
		if err != nil {
			return f, err
		}
		f.records[kind.table] = len(ids)
	}
	if f.accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return f, err
	}
	if f.recurring, err = kernelread.Recurring(r); err != nil {
		return f, err
	}
	f.members, err = kernel.List(r, kernel.Members)
	f.fixed = f.amounts()
	return f, err
}

// withAmounts are the kinds of record that hold an amount in a currency, whatever the amount is.
var withAmounts = []string{
	kernel.Accounts.Table(), kernel.Transactions.Table(), kernel.Recurring.Table(), kernel.Budgets.Table(),
	kernel.Goals.Table(), kernel.Holdings.Table(), kernel.RealizedSales.Table(), kernel.BalanceSnapshots.Table(),
	kernel.Earmarks.Table(), kernel.Plans.Table(), kernel.SharedExpenses.Table(), kernel.Settlements.Table(),
	kernel.SweepRules.Table(), kernel.DebtPayments.Table(),
}

// amounts reports whether anything is counted in the household's currency: a record, one of the amounts
// that are saved as plain numbers, or an exchange rate, which says what a unit is worth in it. A rate
// that cannot be read has left its day.
func (f facts) amounts() bool {
	limit := func(id string) bool { return f.limits.Thresholds[id] > 0 }
	return f.prefs.MonthlyIncomeMinor != 0 || f.prefs.BudgetPaycheckMinMinor != 0 || f.prefs.SweepBufferMinor != 0 ||
		f.prefs.RoundUpGranularityMinor != 0 || f.settings.FlexBudget != 0 ||
		len(f.settings.FXRates)+len(f.settings.FXUpdatedAt) > 0 ||
		slices.ContainsFunc([]string{notify.RuleLarge, notify.RuleLowBalance, notify.RulePaycheck, notify.RuleUnusual}, limit) ||
		slices.ContainsFunc(withAmounts, func(table string) bool { return f.records[table] > 0 })
}

// chosen reports whether the saved currency is the household's own choice. Older versions left no mark
// when it was changed in their settings: a currency that is not the preset one was chosen by somebody.
func (f facts) chosen() bool {
	return f.confirmed || f.fixed || f.settings.BaseCurrency != preset && f.settings.BaseCurrency != ""
}

// weekChosen reports the same of the first day of the week. Whoever has decided the currency has seen
// the days that belong to it.
func (f facts) weekChosen() bool {
	return f.week || f.chosen() || f.prefs.WeekStart != prefs.Default().WeekStart
}

// empty reports whether nobody has entered anything: no record, no name and no amount. How somebody
// arranged Home is not something they entered.
func (f facts) empty() bool {
	if f.fixed || slices.ContainsFunc(f.members, func(m domain.Member) bool { return !unnamed(m) }) {
		return false
	}
	for table, count := range f.records {
		if count > 0 && table != kernel.Members.Table() && table != kernel.Placements.Table() {
			return false
		}
	}
	return true
}
