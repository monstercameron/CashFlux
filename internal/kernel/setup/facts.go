// SPDX-License-Identifier: MIT

package setup

import (
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/memberrole"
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

// read loads the facts for a command. It looks at every kind of record, so nothing is changed in a
// household with one that cannot be read.
func read(r kernel.Reader) (facts, error) { return readWith(r, recordCounts) }

// readShown loads them for the page, which Home asks for on every visit. It looks only at the records
// that the page tells something about.
func readShown(r kernel.Reader) (facts, error) { return readWith(r, shownCounts) }

func readWith(r kernel.Reader, count func(kernel.Reader) (map[string]int, error)) (facts, error) {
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
	f.records, err = count(r)
	if err != nil {
		return f, err
	}
	if f.accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return f, err
	}
	if f.recurring, err = kernelread.Recurring(r); err != nil {
		return f, err
	}
	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return f, err
	}
	f.members = memberrole.Ordered(members)
	planned, err := amountsInValues(r, f.settings)
	f.fixed = planned || f.amounts()
	return f, err
}

// recordCounts returns the exact count for Categories and 0/1 presence for all other household tables.
func recordCounts(r kernel.Reader) (map[string]int, error) {
	out := make(map[string]int, len(household))
	categoriesTable := kernel.Categories.Table()
	for _, kind := range household {
		if kind.table == categoriesTable {
			cats, err := kernel.List(r, kernel.Categories)
			if err != nil {
				return nil, err
			}
			out[kind.table] = len(cats)
			continue
		}
		any, err := kind.hasAny(r)
		if err != nil {
			return nil, err
		}
		if any {
			out[kind.table] = 1
		}
	}
	return out, nil
}

// shownCounts is recordCounts for the page: the kinds that it names, and of the others only as many as
// it takes to know whether an amount is recorded and whether the household is in use. Those that it
// does not need are missing.
func shownCounts(r kernel.Reader) (map[string]int, error) {
	out := make(map[string]int, len(household))
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	out[kernel.Categories.Table()] = len(categories)
	for _, look := range []func(kernel.Reader, map[string]int) error{
		lookAt(kernel.Accounts), liveBills, lookAt(kernel.Transactions), liveBudgets, lookAt(kernel.Goals),
	} {
		if err := look(r, out); err != nil {
			return nil, err
		}
	}
	for _, tables := range [][]string{withAmounts, carriers} {
		for _, table := range tables {
			if slices.ContainsFunc(tables, func(table string) bool { return out[table] > 0 }) {
				break
			}
			at := slices.IndexFunc(household, func(kind recordKind) bool { return kind.table == table })
			any, err := household[at].hasAny(r)
			if err != nil {
				return nil, err
			}
			if any {
				out[table] = 1
			}
		}
	}
	return out, nil
}

// errThere ends the look at a table with its first record.
var errThere = errors.New("setup: there is one")

// lookAt notes whether there is a record of a kind. Other pages list these kinds as well, and what is
// decoded here is kept for them, which kernel.HasAny does not do.
func lookAt[T any](c kernel.Collection[T]) func(kernel.Reader, map[string]int) error {
	return func(r kernel.Reader, out map[string]int) error {
		err := kernel.Each(r, c, func(T) error { return errThere })
		if errors.Is(err, errThere) {
			out[c.Table()], err = 1, nil
		}
		return err
	}
}

// withAmounts are the kinds of record that hold an amount in a currency, whatever the amount is.
var withAmounts = []string{
	kernel.Accounts.Table(), kernel.Transactions.Table(), kernel.Recurring.Table(), kernel.Budgets.Table(),
	kernel.Goals.Table(), kernel.Holdings.Table(), kernel.RealizedSales.Table(), kernel.BalanceSnapshots.Table(),
	kernel.Earmarks.Table(), kernel.Plans.Table(), kernel.SharedExpenses.Table(), kernel.Settlements.Table(),
	kernel.SweepRules.Table(), kernel.DebtPayments.Table(),
}

// amountsInValues reports whether a plan, a page or a saved view holds an amount.
func amountsInValues(r kernel.Reader, household settings.Settings) (bool, error) {
	value := func(name string, preserved bool) (string, error) {
		space := kernel.Values
		if preserved {
			space = kernel.SettingValues
		}
		raw, _, err := kernel.Value(r, space, name)
		return raw, err
	}
	for _, place := range mainmoney.Places() {
		raw, err := value(place.Key, place.Preserved)
		if err != nil {
			return false, err
		}
		if len(place.Read(raw, household.BaseCurrency, household.TwoDecimals)) > 0 {
			return true, nil
		}
	}
	return mainmoney.Entered(value)
}

// amounts reports whether anything else is counted in the household's currency: a record, an amount in
// the settings, or an exchange rate, which says what a unit is worth in it. A rate that cannot be read
// has left its day.
func (f facts) amounts() bool {
	return len(mainmoney.InSettings(f.settings.FlexBudget, f.prefs, f.limits, f.settings.BaseCurrency)) > 0 ||
		len(f.settings.FXRates)+len(f.settings.FXUpdatedAt) > 0 ||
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

func liveBills(r kernel.Reader, out map[string]int) error {
	return kernel.EachRef(r, kernel.Recurring, func(b *domain.Recurring) error {
		if b.RemovedOn.IsZero() {
			out[kernel.Recurring.Table()]++
		}
		return nil
	})
}

func liveBudgets(r kernel.Reader, out map[string]int) error {
	return kernel.EachRef(r, kernel.Budgets, func(b *domain.Budget) error {
		if b.EndedOn.IsZero() {
			out[kernel.Budgets.Table()]++
		}
		return nil
	})
}
