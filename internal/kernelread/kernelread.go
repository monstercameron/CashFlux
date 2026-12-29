// SPDX-License-Identifier: MIT

// Package kernelread loads the inputs that several kernel areas hand to the same calculation:
// the variables a condition may use, the evaluation of budgets, and the household's preferences.
package kernelread

import (
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/duedate"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/memberprefs"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/revalue"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/txncontext"
)

// PreferencesKey is the name the household's preferences are stored under in SettingValues.
const PreferencesKey = "cashflux:prefs"

// Preferences returns the household's preferences with defaults applied.
func Preferences(r kernel.Reader) (prefs.Prefs, error) {
	p := prefs.Default()
	if _, err := kernel.ReadSaved(r, kernel.SettingValues, PreferencesKey, &p); err != nil {
		return p, err
	}
	if p.PayCycleAnchor != "" && Payday(p).IsZero() {
		if err := kernel.MayGuess(r, PreferencesKey); err != nil {
			return p, err
		}
		p.PayCycleAnchor = ""
	}
	return p.Normalize(), nil
}

// DateStyle returns how days are written for member: the style they chose for themselves, else the household's.
// An empty member is somebody the household does not know, who sees days as the household does.
func DateStyle(r kernel.Reader, member string) (prefs.DateStyle, error) {
	p, err := Preferences(r)
	if err != nil || member == "" {
		return p.DateStyle, err
	}
	who, _, err := kernel.Get(r, kernel.Members, member)
	if err != nil {
		return p.DateStyle, err
	}
	if own := prefs.DateStyle(memberprefs.Resolve(who, string(p.DateStyle)).DateStyle); own.Valid() {
		return own, nil
	}
	return p.DateStyle, nil
}

// LanguageKey is the name the language of the app is stored under in SettingValues. Nothing is there for English.
const LanguageKey = "cashflux:active-lang"

func language(r kernel.Reader) (string, error) {
	tag, _, err := kernel.Value(r, kernel.SettingValues, LanguageKey)
	if err != nil {
		return "", fmt.Errorf("read the language: %w", err)
	}
	return tag, nil
}

// TypedDays returns how member writes a day in one line of text: with Spanish words when the app is in Spanish, and so that 3/4 is the day that the app itself
// would write that way. A style with the name of the month does not say it. English then puts the month
// first, as it always has here. In another language nobody knows, and 3/4 is left for the person to say.
// "Next friday" is one in the next week of the household.
func TypedDays(r kernel.Reader, member string) (duedate.How, error) {
	style, err := DateStyle(r, member)
	if err != nil {
		return duedate.How{}, err
	}
	language, err := language(r)
	if err != nil {
		return duedate.How{}, err
	}
	household, err := Preferences(r)
	if err != nil {
		return duedate.How{}, err
	}
	how := duedate.How{Spanish: strings.HasPrefix(language, "es"), WeekStart: household.WeekStartWeekday()}
	switch {
	case style == prefs.DateEU:
		how.Order = duedate.DayFirst
	case style != prefs.DateUS && language != "" && !strings.HasPrefix(language, "en"):
		how.Order = duedate.EitherWay
	}
	return how, nil
}

// Rates returns the household's exchange rates and base currency.
func Rates(s settings.Settings) currency.Rates {
	return s.RatesIn(s.BaseCurrency)
}

// Units returns the decimals that the household counts each currency in.
func Units(r kernel.Reader) (currency.Units, error) {
	household, err := kernel.Settings(r)
	return household.TwoDecimals, err
}

// Budgets returns what evaluating a budget in the period containing now needs.
func Budgets(r kernel.Reader, now time.Time) (budgeting.ViewInput, error) {
	var in budgeting.ViewInput
	p, err := Preferences(r)
	if err != nil {
		return in, err
	}
	wall := dateutil.WallClockUTC(now)
	in.Period = budgeting.ViewPeriod{Anchor: wall, Now: wall, WeekStart: p.WeekStartWeekday()}
	if p.PayCycleAnchor != "" {
		if in.Period.PayCycleAnchor, err = time.Parse(time.DateOnly, p.PayCycleAnchor); err != nil {
			return in, fmt.Errorf("read pay cycle: %w", err)
		}
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return in, err
	}
	in.Rates, in.Base, in.PoolRollover = Rates(household), household.BaseCurrency, p.BudgetRolloverLeftover
	in.HouseholdMethod = budgeting.ParseMethodology(household.BudgetMethodology)
	if in.Everyday, err = FlexPlan(r, household); err != nil {
		return in, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return in, err
	}
	if in.Transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return in, err
	}
	if in.Accounts, err = Accounts(r); err != nil {
		return in, err
	}
	if in.Categories, err = kernel.List(r, kernel.Categories); err != nil {
		return in, err
	}
	if in.Recurring, err = RecurringWithRemoved(r); err != nil {
		return in, err
	}
	if err := kernel.Turn(r); err != nil {
		return in, err
	}
	ledger := budgeting.WithAccountOwners(budgeting.NewNettedLedgerAsOf(in.Transactions, now, links), in.Accounts)
	in.Ledger = &ledger
	in.Followed = new(budgeting.Followed)
	due := ReadBillsDue(r, now, in.Accounts, in.Transactions, in.Recurring)
	in.StillDue, in.Asks, in.Given = due.StillDue, due.Asks, due.Given
	if in.Matched, err = SpreadMatches(r, links, in.Recurring); err != nil {
		return in, err
	}
	return in, kernel.Turn(r)
}

// HeldBudgets lists the budgets that hold one by one. In the flex method there are none: what a page says about
// a single budget, or offers to do with one, has no meaning then.
func HeldBudgets(r kernel.Reader) ([]domain.Budget, error) {
	method, err := BudgetMethod(r)
	if err != nil {
		return nil, err
	}
	budgets, err := LiveBudgets(r)
	return budgeting.OneByOne(budgets, method), err
}

// BudgetMethod returns how the household budgets.
func BudgetMethod(r kernel.Reader) (budgeting.Methodology, error) {
	household, err := kernel.Settings(r)
	return budgeting.ParseMethodology(household.BudgetMethodology), err
}

// BudgetsInForce counts the budgets that hold today: budgets, or in the flex method the everyday amount.
func BudgetsInForce(r kernel.Reader, budgets int, today time.Time) (int, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return 0, err
	}
	plan, err := FlexPlan(r, household)
	return budgeting.InForce(budgets, budgeting.ParseMethodology(household.BudgetMethodology), plan, today), err
}

// FlexPlan reads what the household allows for everyday spending in the flex method, month by month.
func FlexPlan(r kernel.Reader, household settings.Settings) (budgeting.FlexPlan, error) {
	return kernel.SavedBy(r, kernel.Values, budgeting.FlexPlanKey, func(raw string) (budgeting.FlexPlan, error) {
		return budgeting.ReadFlexPlan(raw, money.New(household.FlexBudget, household.BaseCurrency))
	})
}

// Conditions returns everything a condition may refer to at now, apart from a transaction's own
// names, which txncontext.New adds. They are the names Figures knows, with the same values. A saved condition may have
// names that belong to one record for good, which Calls turns into these.
func Conditions(r kernel.Reader, now time.Time) (txncontext.Dataset, error) {
	var none txncontext.Dataset
	records, err := Records(r, now)
	if err != nil {
		return none, err
	}
	data := records.Data
	worked, err := figures.Of(records, figures.MonthOf(now))
	if err != nil {
		return none, err
	}
	theirs := Replacing(data.Molecules)
	data.Molecules = engineenv.WithDefaultMolecules(data.Molecules)
	vars := worked.Vars(engineenv.Vars(data))
	amounts := map[string]string{}
	base, units := data.Rates.Base, data.Rates.TwoDecimals
	decimals := units.Decimals(base)
	recordAmount := func(name string, v figures.Value) {
		if v.Unit != figures.Amount || len(v.Missing) > 0 {
			return
		}
		if minor, err := v.Minor(decimals); err == nil {
			amounts[name] = units.AmountText(money.New(minor, base))
		}
	}
	for name, about := range worked.BuiltIn {
		if about.Unit != figures.Amount {
			continue
		}
		if v, err := worked.Value(name); err == nil {
			recordAmount(name, v)
		}
	}
	for name, own := range theirs {
		// A condition from before means the household's own definition.
		if v, err := worked.Value(own); err == nil && len(v.Missing) == 0 {
			vars[name] = v.Float()
			delete(amounts, name)
			recordAmount(name, v)
		} else {
			delete(vars, name)
			delete(amounts, name)
		}
	}
	return txncontext.Dataset{
		Vars:         vars,
		Amounts:      amounts,
		Transactions: data.Transactions,
		Accounts:     data.Accounts,
		Categories:   data.Categories,
		CustomFields: data.CustomDefs,
		Rates:        data.Rates,
	}, nil
}

// FreshnessWindows returns how long each kind of account's balance stays current.
func FreshnessWindows(s settings.Settings) freshness.Windows {
	overrides := make(freshness.Windows, len(s.FreshnessOverrides))
	for kind, days := range s.FreshnessOverrides {
		overrides[domain.AccountType(kind)] = days
	}
	return freshness.DefaultWindows().Merge(revalue.DefaultCadences()).Merge(overrides)
}

func into[T any](r kernel.Reader, c kernel.Collection[T], to *[]T) func() error {
	return func() error {
		values, err := kernel.List(r, c)
		*to = values
		return err
	}
}
