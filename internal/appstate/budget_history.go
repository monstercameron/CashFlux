// SPDX-License-Identifier: MIT

package appstate

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

func (a *App) budgetPreferences() (prefs.Prefs, time.Time, error) {
	raw, _, err := a.store.GetSettingKV(prefs.StorageKey)
	if err != nil {
		return prefs.Default(), time.Time{}, fmt.Errorf("read budget preferences: %w", err)
	}
	p, err := prefs.Parse(raw)
	if err != nil {
		return p, time.Time{}, err
	}
	var anchor time.Time
	if p.PayCycleAnchor != "" {
		var err error
		anchor, err = time.Parse(time.DateOnly, p.PayCycleAnchor)
		if err != nil {
			return p, anchor, fmt.Errorf("read budget pay-cycle anchor: %w", err)
		}
	}
	return p, anchor, nil
}

// BudgetViewInput returns a scoped immutable budget evaluation input, using the
// application clock and persisted week-start and pay-cycle preferences.
func (a *App) BudgetViewInput(ref time.Time) (budgeting.ViewInput, error) {
	p, anchor, err := a.budgetPreferences()
	if err != nil {
		return budgeting.ViewInput{}, err
	}
	return a.budgetViewInput(ref, p, anchor), nil
}

func (a *App) budgetViewInput(ref time.Time, p prefs.Prefs, anchor time.Time) budgeting.ViewInput {
	settings := a.Settings()
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	transactions := a.Transactions()
	ledger := budgeting.NewNettedLedger(transactions, a.TxnLinks())
	return budgeting.ViewInput{Ledger: &ledger,
		Period:       budgeting.ViewPeriod{Anchor: ref, Now: a.clock(), WeekStart: p.WeekStartWeekday(), PayCycleAnchor: anchor},
		Transactions: transactions, Categories: a.Categories(), Recurring: a.Recurring(),
		Rates: currency.Rates{Base: base, Rates: settings.FXRates}, Base: base, PoolRollover: p.BudgetRolloverLeftover,
	}
}

// BudgetOverTaskTitle returns the translation key and arguments for a budget
// flag task. Task.Custom preserves these for screen-side translation; Title is
// retained as a readable fallback for older clients and exports.
func BudgetOverTaskTitle(b domain.Budget) (string, []any) {
	if b.IsSaving() {
		return "tasks.budgetSavingShortfall", []any{b.Name}
	}
	return "tasks.budgetOverLimit", []any{b.Name}
}

// PutBudgetAt records a permanent change from the budget's period containing ref,
// replacing later limit changes. Earlier periods retain their recorded amounts.
// Use an explicit ref when editing a viewed past or planned period.
func (a *App) PutBudgetAt(b domain.Budget, ref time.Time) error {
	return a.putBudgetsAt([]domain.Budget{b}, ref)
}
