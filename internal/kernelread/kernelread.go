// SPDX-License-Identifier: MIT

// Package kernelread loads the inputs that several kernel areas hand to the same calculation:
// the variables a condition may use, the evaluation of budgets, and the household's preferences.
package kernelread

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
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
	raw, ok, err := kernel.Value(r, kernel.SettingValues, PreferencesKey)
	if err != nil {
		return p, err
	}
	if ok && strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return p, fmt.Errorf("read preferences: %w", err)
		}
	}
	return p.Normalize(), nil
}

// Rates returns the household's exchange rates and base currency.
func Rates(s settings.Settings) currency.Rates {
	return currency.Rates{Base: s.BaseCurrency, Rates: s.FXRates}
}

// Budgets returns what evaluating a budget in the period containing now needs.
func Budgets(r kernel.Reader, now time.Time) (budgeting.ViewInput, error) {
	var in budgeting.ViewInput
	p, err := Preferences(r)
	if err != nil {
		return in, err
	}
	in.Period = budgeting.ViewPeriod{Anchor: now, Now: now, WeekStart: p.WeekStartWeekday()}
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
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return in, err
	}
	if in.Transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return in, err
	}
	if in.Categories, err = kernel.List(r, kernel.Categories); err != nil {
		return in, err
	}
	if in.Recurring, err = kernel.List(r, kernel.Recurring); err != nil {
		return in, err
	}
	ledger := budgeting.NewNettedLedger(in.Transactions, links)
	in.Ledger = &ledger
	return in, nil
}

// Conditions returns everything a condition may refer to at now, apart from a transaction's own
// names, which txncontext.New adds.
func Conditions(r kernel.Reader, now time.Time) (txncontext.Dataset, error) {
	var none txncontext.Dataset
	household, err := kernel.Settings(r)
	if err != nil {
		return none, err
	}
	p, err := Preferences(r)
	if err != nil {
		return none, err
	}
	data := engineenv.Data{Now: now, Rates: Rates(household), WeekStart: p.WeekStartWeekday()}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return none, err
	}
	molecules, err := kernel.List(r, kernel.Molecules)
	if err != nil {
		return none, err
	}
	for _, load := range []func() error{
		into(r, kernel.Accounts, &data.Accounts),
		into(r, kernel.Transactions, &data.Transactions),
		into(r, kernel.Members, &data.Members),
		into(r, kernel.Budgets, &data.Budgets),
		into(r, kernel.Goals, &data.Goals),
		into(r, kernel.Tasks, &data.Tasks),
		into(r, kernel.Recurring, &data.Recurring),
		into(r, kernel.Categories, &data.Categories),
		into(r, kernel.CustomFields, &data.CustomDefs),
	} {
		if err := load(); err != nil {
			return none, err
		}
	}
	data.Molecules = engineenv.WithDefaultMolecules(molecules)
	data.Ledger = budgeting.NewNettedLedger(data.Transactions, links)
	return txncontext.Dataset{
		Vars:         engineenv.Vars(data),
		Transactions: data.Transactions,
		Accounts:     data.Accounts,
		Categories:   data.Categories,
		CustomFields: data.CustomDefs,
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
