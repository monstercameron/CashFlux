// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

// repairBudgetStarts returns what puts the first day of received budgets on that of a period, as reading a
// household does (see budgeting.MendFirstDay). A device with an older app can send one that begins within a
// period. raw is the household as it is stored, and ds the same after reading it. Every device comes to the
// same record.
func repairBudgetStarts(raw []byte, ds store.Dataset, applied []store.RecordChange) ([]store.RecordChange, error) {
	received := func(id string) bool {
		return slices.ContainsFunc(applied, func(c store.RecordChange) bool { return c.Table == budgetTable && c.ID == id })
	}
	if !slices.ContainsFunc(applied, func(c store.RecordChange) bool { return c.Table == budgetTable }) {
		return nil, nil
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
		if i < 0 || !received(was.ID) || ds.Budgets[i].EffectiveFrom.Equal(was.EffectiveFrom) {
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
