// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/store"
)

// repairBudgetStarts returns what puts the first day of received budgets on that of a period, as reading a
// household does (see budgeting.MendFirstDay). A device with an older app can send one that begins within a
// period. A budget that was added or changed on one device while another one got other weeks for the household counts
// by those from the period that runs today on, see budgeting.ChangeGrid. raw is the household as it is stored, and ds
// the same after reading it. Every device comes to the same record.
func repairBudgetStarts(raw []byte, ds store.Dataset, applied []store.RecordChange, today time.Time) ([]store.RecordChange, error) {
	received := func(id string) bool {
		return slices.ContainsFunc(applied, func(c store.RecordChange) bool { return c.Table == budgetTable && c.ID == id })
	}
	weeks := slices.ContainsFunc(applied, func(c store.RecordChange) bool { return isPreferences(c) })
	if !weeks && !slices.ContainsFunc(applied, func(c store.RecordChange) bool { return c.Table == budgetTable }) {
		return nil, nil
	}
	moved, err := settleWeeks(&ds, func(id string) bool { return weeks || received(id) }, today)
	if err != nil {
		return nil, err
	}
	var stored struct{ Budgets []json.RawMessage }
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("syncengine: read stored budgets: %w", err)
	}
	var out []store.RecordChange
	for _, before := range stored.Budgets {
		var was domain.Budget
		if err := json.Unmarshal(before, &was); err != nil {
			return nil, fmt.Errorf("syncengine: read stored budget: %w", err)
		}
		i := slices.IndexFunc(ds.Budgets, func(b domain.Budget) bool { return b.ID == was.ID })
		if i < 0 || !moved[was.ID] && (!received(was.ID) || ds.Budgets[i].EffectiveFrom.Equal(was.EffectiveFrom)) {
			continue
		}
		after, err := json.Marshal(ds.Budgets[i])
		if err != nil {
			return nil, fmt.Errorf("syncengine: write budget %s: %w", was.ID, err)
		}
		out = append(out, store.RecordChange{Table: budgetTable, ID: was.ID, Before: before, After: after})
	}
	return out, nil
}

// settleWeeks lets budgets count by the weeks of the household from the period that runs today on, when they still count
// by others. It returns which ones it changed. Without a day it does nothing.
func settleWeeks(ds *store.Dataset, looksAt func(id string) bool, today time.Time) (map[string]bool, error) {
	grid, known := store.BudgetGrid(*ds)
	moved := map[string]bool{}
	if !known || today.IsZero() {
		return moved, nil
	}
	for i, b := range ds.Budgets {
		if !looksAt(b.ID) || !budgeting.OtherGrid(b, grid) {
			continue
		}
		var err error
		if ds.Budgets[i], err = budgeting.ChangeGrid(b, grid, grid, today); err != nil {
			return nil, fmt.Errorf("syncengine: weeks of budget %s: %w", b.ID, err)
		}
		moved[b.ID] = true
	}
	return moved, nil
}

// repairWeeks does that for a household that was put together from two copies.
func repairWeeks(ds *store.Dataset, today time.Time) ([]store.RecordChange, error) {
	before := slices.Clone(ds.Budgets)
	moved, err := settleWeeks(ds, func(string) bool { return true }, today)
	if err != nil {
		return nil, err
	}
	var out []store.RecordChange
	for i, b := range ds.Budgets {
		if !moved[b.ID] {
			continue
		}
		was, err := json.Marshal(before[i])
		if err != nil {
			return nil, fmt.Errorf("syncengine: write budget %s: %w", b.ID, err)
		}
		is, err := json.Marshal(b)
		if err != nil {
			return nil, fmt.Errorf("syncengine: write budget %s: %w", b.ID, err)
		}
		out = append(out, store.RecordChange{Table: budgetTable, ID: b.ID, Before: was, After: is})
	}
	return out, nil
}

// isPreferences reports whether a change is one of the preferences, which say by which weeks budgets count.
func isPreferences(c store.RecordChange) bool {
	return c.Table == settingValueTable && c.ID == kernelread.PreferencesKey
}
