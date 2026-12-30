// SPDX-License-Identifier: MIT

package appstate

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/smartengine"
)

// SmartInput builds the smartengine.Input snapshot from the household's live
// records, including linked refunds and Bills due dates marked as paid.
func (a *App) SmartInput(ledger budgeting.NettedLedger, weekStart time.Weekday, now time.Time) smartengine.Input {
	s := a.Settings()
	base := s.BaseCurrency
	if base == "" {
		base = "USD"
	}
	return smartengine.Input{
		Ledger:          ledger,
		Now:             now,
		Base:            base,
		Rates:           s.RatesIn(base),
		WeekStart:       weekStart,
		Accounts:        a.Accounts(),
		Transactions:    a.Transactions(),
		Categories:      a.Categories(),
		Budgets:         a.Budgets(),
		Goals:           a.Goals(),
		Recurring:       a.Recurring(),
		Members:         a.Members(),
		Tasks:           a.Tasks(),
		Subscriptions:   a.Cancellations(),
		PaidOccurrences: a.BillMatchPaidOccurrences(),
		Refunds:         repay.Refunds(a.TxnLinks()),
		Dealt:           a.BillSettled(),
	}
}

// AuditInput reads fresh fallible household records from the store for the
// assistant audit, including linked refunds and Bills due dates marked as paid.
func (a *App) AuditInput(now time.Time) (smartengine.Input, error) {
	if a == nil || a.Store() == nil {
		return smartengine.Input{}, fmt.Errorf("local workspace is unavailable")
	}
	st := a.Store()
	settings, err := st.GetSettings()
	if err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit settings: %w", err)
	}
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	if !currency.Valid(base) {
		return smartengine.Input{}, fmt.Errorf("audit base currency %q is unsupported", base)
	}
	in := smartengine.Input{Now: now, Base: base, Rates: settings.RatesIn(base)}
	if in.Accounts, err = st.ListAccounts(); err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit accounts: %w", err)
	}
	if in.Transactions, err = st.ListTransactions(); err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit transactions: %w", err)
	}
	if in.Categories, err = a.CategoriesChecked(); err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit categories: %w", err)
	}
	if in.Budgets, err = st.ListBudgets(); err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit budgets: %w", err)
	}
	if in.Goals, err = st.ListGoals(); err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit goals: %w", err)
	}
	if in.Recurring, err = st.ListRecurring(); err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit recurring: %w", err)
	}
	if in.Members, err = st.ListMembers(); err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit members: %w", err)
	}
	if in.Tasks, err = st.ListTasks(); err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit tasks: %w", err)
	}
	if in.Subscriptions, err = st.ListSubscriptionCancellations(); err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit cancellations: %w", err)
	}
	if in.Aliases, err = st.ListPayeeAliases(); err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit aliases: %w", err)
	}
	links, err := st.ListTxnLinks()
	if err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit transaction links: %w", err)
	}
	in.Ledger = budgeting.NewNettedLedgerAsOf(in.Transactions, now, links)
	in.Refunds = repay.Refunds(links)
	paidRaw, _, err := st.GetKV(bills.PaidKey)
	if err != nil {
		return smartengine.Input{}, fmt.Errorf("read audit paid bills: %w", err)
	}
	marked, err := bills.Paid(paidRaw)
	if err != nil {
		return smartengine.Input{}, fmt.Errorf("decode audit paid bills: %w", err)
	}
	in.Dealt = bills.SettledBy(marked, links, func(key string) (bool, error) {
		_, booked, err := st.GetKV(key)
		return booked, err
	})
	in.PaidOccurrences = map[string]bool{}
	for _, link := range links {
		if id, due, ok := link.OccurrenceRef(); ok {
			in.PaidOccurrences[billmatch.Key(id, due)] = true
		}
	}
	return in, nil
}
