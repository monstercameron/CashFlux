// SPDX-License-Identifier: MIT

package setup

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// The names of what this area stores, in kernel.Values.
const (
	keySample    = "cashflux:sampleActive"
	keyConfirmed = "cashflux:setup:currencyConfirmed"
	keySkipped   = "cashflux:setup:skipped"
	set          = "1"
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
	// confirmed is set when somebody has chosen the currency, and fixed when an amount is recorded.
	confirmed, fixed bool
	skipped          []Step
	accounts         []domain.Account
	recurring        []domain.Recurring
	members          []domain.Member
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
	for _, name := range []string{keySample, keyConfirmed, keySkipped} {
		if values[name], _, err = kernel.Value(r, kernel.Values, name); err != nil {
			return f, err
		}
	}
	f.sample, f.confirmed = values[keySample] == set, values[keyConfirmed] == set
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

// amounts reports whether an amount is recorded anywhere. The typed income and the flexible budget are
// plain numbers in the household's currency.
func (f facts) amounts() bool {
	return f.prefs.MonthlyIncomeMinor != 0 || f.settings.FlexBudget != 0 ||
		slices.ContainsFunc(withAmounts, func(table string) bool { return f.records[table] > 0 })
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
