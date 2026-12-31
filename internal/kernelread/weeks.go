// SPDX-License-Identifier: MIT

package kernelread

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

const overflowPoolKeyPrefix = "cashflux:budgets:overflow-pool:"

// Payday returns the saved day on which pay came in, or zero for none and for one nobody can read.
func Payday(p prefs.Prefs) time.Time {
	day, err := time.Parse(time.DateOnly, p.PayCycleAnchor)
	if err != nil {
		return time.Time{}
	}
	return day
}

// Grid returns how days fall into the periods of budgets.
func Grid(p prefs.Prefs) budgeting.Grid {
	return budgeting.Grid{WeekStart: p.WeekStartWeekday(), Payday: Payday(p)}
}

// MoveBudgets lets the budgets count by other weeks from the period that runs on, see budgeting.ChangeGrid. Every command
// that saves another first day of the week or another payday calls it in the same commit. With the same preferences
// twice it moves only those that count by weeks which the household does not have any more.
func MoveBudgets(tx *kernel.Tx, was, next prefs.Prefs) error {
	return moveBudgets(tx, Grid(was), Grid(next), func(string) bool { return true })
}

// SettleBudgets lets budgets count by the weeks of the household that still count by others, and that a command writes:
// one that an Undo brings back from before a change of the weeks, or one that came with another household. When the
// command changes the weeks itself, such as an Undo of that, it looks at all of them. An Undo that puts back what stood
// there before changes nothing else.
func SettleBudgets(tx *kernel.Tx) error {
	weeks := kernel.RecordRef{Table: kernel.SettingValues.Table(), ID: PreferencesKey}
	all := tx.Writes(weeks)
	if tx.Undoing() && !all {
		since, err := tx.Since()
		if err != nil || !since.Changed(weeks) {
			return err
		}
	}
	p, err := Preferences(tx)
	if err != nil {
		return err
	}
	return moveBudgets(tx, Grid(p), Grid(p), func(id string) bool { return all || tx.Writes(kernel.RefOf(kernel.Budgets, id)) })
}

// moveBudgets leaves removed budgets alone: they end before the weeks change, and one that comes back is moved then. If
// it wrote them, undoing the removal would take the change of the weeks back too.
func moveBudgets(tx *kernel.Tx, from, to budgeting.Grid, moves func(id string) bool) error {
	budgets, err := LiveBudgets(tx)
	if err != nil {
		return err
	}
	for _, budget := range budgets {
		if !moves(budget.ID) {
			continue
		}
		moved, err := budgeting.ChangeGrid(budget, from, to, tx.Today())
		if err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Budgets, moved); err != nil {
			return err
		}
		if len(budget.PeriodPoolCovers) == 0 {
			continue
		}
		if err := rekeyBudgetPoolDraws(tx, budget, from, to); err != nil {
			return err
		}
	}
	return nil
}

func rekeyBudgetPoolDraws(tx *kernel.Tx, budget domain.Budget, from, to budgeting.Grid) error {
	keys := slices.Sorted(maps.Keys(budget.PeriodPoolCovers))
	mapping, err := budgeting.MapGridKeys(budget, from, to, tx.Today(), keys)
	if err != nil {
		return err
	}
	changed := false
	for orig, next := range mapping {
		if orig != next {
			changed = true
			break
		}
	}
	if !changed {
		return nil
	}
	cur := budget.Limit.Currency
	if cur == "" {
		settings, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		cur = settings.BaseCurrency
	}
	return rekeyPoolLedger(tx, cur, budget.ID, mapping)
}

func rekeyPoolLedger(tx *kernel.Tx, cur, budgetID string, mapping map[string]string) error {
	if cur == "" {
		return nil
	}
	key := overflowPoolKeyPrefix + cur
	raw, _, err := kernel.Value(tx, kernel.Values, key)
	if err != nil || raw == "" {
		return err
	}
	var ledger domain.OverflowPoolLedger
	if err := json.Unmarshal([]byte(raw), &ledger); err != nil {
		return fmt.Errorf("rekey overflow pool %s: %w", cur, err)
	}
	updated := false
	for i := range ledger.Draws {
		if ledger.Draws[i].BudgetID != budgetID {
			continue
		}
		if next, ok := mapping[ledger.Draws[i].PeriodStart]; ok && next != ledger.Draws[i].PeriodStart {
			ledger.Draws[i].PeriodStart = next
			updated = true
		}
	}
	if !updated {
		return nil
	}
	if ledger.Currency == "" {
		ledger.Currency = cur
	}
	data, err := json.Marshal(ledger)
	if err != nil {
		return fmt.Errorf("encode overflow pool %s: %w", cur, err)
	}
	return kernel.SetValue(tx, kernel.Values, key, string(data))
}
