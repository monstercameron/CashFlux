// SPDX-License-Identifier: MIT

package appstate

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/validate"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// PutBudgetsAtomic validates and persists budget creates and updates as
// one SQLite transaction. No budget changes are visible if validation or the
// underlying transaction fails.
func (a *App) PutBudgetsAtomic(writes []domain.Budget) error {
	return a.PutBudgetsAtomicAt(writes, a.clock())
}

// PutBudgetsAtomicAt records each budget's history from its own period containing
// ref and commits creates and updates together. Existing history remains owned
// by the stored row; new rows start their history at ref. Drafts are not mutated.
func (a *App) PutBudgetsAtomicAt(writes []domain.Budget, ref time.Time) error {
	return a.putBudgetsAt(writes, ref)
}

// putBudgetsAt snapshots preferences and the budget index once. Both the single
// upsert and batch APIs use the same history and validation policy.
func (a *App) putBudgetsAt(writes []domain.Budget, ref time.Time) error {
	if err := a.roleGuard(); err != nil {
		return err
	}
	if len(writes) == 0 {
		return fmt.Errorf("appstate: budget batch is empty")
	}
	p, anchor, err := a.budgetPreferences()
	if err != nil {
		return err
	}
	prepared := make([]domain.Budget, len(writes))
	base := a.baseCurrency()
	seen := make(map[string]bool, len(writes))
	current := make(map[string]domain.Budget, len(writes))
	for _, budget := range a.Budgets() {
		current[budget.ID] = budget
	}
	for i, budget := range writes {
		budget = budget.WithBaseCurrency(base)
		if seen[budget.ID] {
			return fmt.Errorf("appstate: budget %q appears more than once in batch", budget.ID)
		}
		seen[budget.ID] = true
		var previous *domain.Budget
		if old, ok := current[budget.ID]; ok {
			old = old.WithBaseCurrency(base)
			previous = &old
		}
		prepared[i], err = budgeting.PrepareBudgetWrite(budget, previous, ref, p.WeekStartWeekday(), anchor)
		if err != nil {
			return err
		}
		budget = prepared[i]
		if is := validate.ValidateBudget(budget); !is.OK() {
			return fmt.Errorf("appstate: validate budget %q: %w", budget.ID, is)
		}
		if err := a.validateCustom("budget", budget.Custom); err != nil {
			return fmt.Errorf("appstate: validate custom fields for budget %q: %w", budget.ID, err)
		}
	}
	// Most writes cannot fire an automation. When one is configured, net the
	// ledger once for the whole batch and evaluate each new state only once.
	// Only a newly-over state needs the corresponding old-state evaluation.
	fire := false
	if !a.triggersSuspended && a.watchesBudgetExceeded() {
		in := a.budgetViewInput(a.clock(), p, anchor)
		for _, budget := range prepared {
			next := budgeting.EvaluateViewBudget(budget, in)
			if !next.Valid || next.Status.State != budgeting.StateOver {
				continue
			}
			if old, ok := current[budget.ID]; ok {
				before := budgeting.EvaluateViewBudget(old, in)
				if before.Valid && before.Status.State == budgeting.StateOver {
					continue
				}
			}
			fire = true
		}
	}
	// Keep the single-row store boundary (and its change-capture hooks) for
	// upserts; multi-row actions use the transactional batch boundary.
	if len(prepared) == 1 {
		err = a.store.PutBudget(prepared[0])
	} else {
		err = a.store.PutBudgetsAtomic(prepared)
	}
	if err != nil {
		return fmt.Errorf("appstate: commit budget batch: %w", err)
	}
	for _, budget := range prepared {
		a.log.Info("budget saved", "id", budget.ID)
	}
	if fire {
		a.RunTriggered(workflow.TriggerBudgetExceeded, nil)
	}
	return nil
}
