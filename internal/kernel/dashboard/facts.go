// SPDX-License-Identifier: MIT

package dashboard

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/revalue"
	"github.com/monstercameron/CashFlux/internal/scope"
)

// facts are the records behind one reading of the page. All figures come from the same facts, so
// two tiles can never disagree.
type facts struct {
	r     kernel.Reader
	view  View
	now   time.Time
	today time.Time
	rates currency.Rates
	// windows say after how many days a balance needs confirming.
	windows freshness.Windows

	// household is every account and accounts those in view.
	household, accounts []domain.Account
	// all is every transaction and transactions those in view, both as they were entered.
	all, transactions []domain.Transaction
	// everything is every transaction and ledger those in view, both after refunds.
	everything, ledger budgeting.NettedLedger

	categories []domain.Category
	budgets    []domain.Budget
	recurring  []domain.Recurring
	goals      []domain.Goal
	tasks      []domain.Task
}

// tomorrow is the first moment that is not part of today.
func (f *facts) tomorrow() time.Time { return f.today.AddDate(0, 0, 1) }

// current reports whether today is part of the period.
func (f *facts) current() bool {
	return !f.today.Before(f.view.Start) && f.today.Before(f.view.End)
}

// anchor is the day trailing figures end on: today, or the last day of a period without today.
func (f *facts) anchor() time.Time {
	if f.current() {
		return f.today
	}
	return f.view.End.AddDate(0, 0, -1)
}

func read(r kernel.Reader, now, today time.Time, view View) (*facts, error) {
	f := &facts{r: r, view: view, now: now, today: today}
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	f.rates = currency.Rates{Base: settings.BaseCurrency, Rates: settings.FXRates}
	overrides := make(freshness.Windows, len(settings.FreshnessOverrides))
	for kind, days := range settings.FreshnessOverrides {
		overrides[domain.AccountType(kind)] = days
	}
	f.windows = freshness.DefaultWindows().Merge(revalue.DefaultCadences()).Merge(overrides)
	if err := f.records(); err != nil {
		return nil, err
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	ids := scope.ResolveScope(f.household, view.Scope, func(a domain.Account) string { return a.Institution })
	f.accounts = scope.ApplyScopeToAccounts(f.household, ids)
	f.everything = budgeting.NewNettedLedger(f.all, links)
	f.transactions, f.ledger = f.all, f.everything
	if !view.Scope.IsAll() || len(f.accounts) != len(f.household) {
		f.transactions = scope.ApplyScopeToTxns(f.all, ids)
		f.ledger = budgeting.NettedLedger(scope.ApplyScopeToTxns(f.everything, ids))
	}
	return f, nil
}

func (f *facts) records() (err error) {
	if f.household, err = kernel.List(f.r, kernel.Accounts); err != nil {
		return err
	}
	if f.all, err = kernel.List(f.r, kernel.Transactions); err != nil {
		return err
	}
	if f.categories, err = kernel.List(f.r, kernel.Categories); err != nil {
		return err
	}
	if f.budgets, err = kernel.List(f.r, kernel.Budgets); err != nil {
		return err
	}
	if f.recurring, err = kernel.List(f.r, kernel.Recurring); err != nil {
		return err
	}
	if f.goals, err = kernel.List(f.r, kernel.Goals); err != nil {
		return err
	}
	f.tasks, err = kernel.List(f.r, kernel.Tasks)
	return err
}

// hasRate reports whether amounts in a currency can be part of a total.
func (f *facts) hasRate(code string) bool {
	if code == "" || code == f.rates.Base {
		return true
	}
	rate, ok := f.rates.Rates[code]
	return ok && rate > 0
}

// convertible leaves out the accounts without an exchange rate and lists their currencies.
func (f *facts) convertible(accounts []domain.Account) ([]domain.Account, []string) {
	kept := make([]domain.Account, 0, len(accounts))
	missing := map[string]bool{}
	for _, account := range accounts {
		switch {
		case !account.CountsInNetWorth():
		case f.hasRate(account.Currency):
			kept = append(kept, account)
		default:
			missing[account.Currency] = true
		}
	}
	return kept, slices.Sorted(maps.Keys(missing))
}

// between keeps the transactions dated in [start, end) that have an exchange rate, and lists the
// currencies of those that have none and would have counted as income or spending.
func (f *facts) between(ledger budgeting.NettedLedger, start, end time.Time) (budgeting.NettedLedger, []string) {
	kept := make(budgeting.NettedLedger, 0, len(ledger))
	missing := map[string]bool{}
	for _, txn := range ledger {
		if txn.Date.Before(start) || !txn.Date.Before(end) {
			continue
		}
		if f.hasRate(txn.Amount.Currency) {
			kept = append(kept, txn)
		} else if !txn.IsTransfer() && txn.CountsInReports() && !txn.Amount.IsZero() {
			missing[txn.Amount.Currency] = true
		}
	}
	return kept, slices.Sorted(maps.Keys(missing))
}

// categoryName returns a category's name, empty when it has none.
func (f *facts) categoryName(id string) string {
	for _, category := range f.categories {
		if category.ID == id {
			return category.Name
		}
	}
	return ""
}
