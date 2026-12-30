// SPDX-License-Identifier: MIT

package store

import (
	"encoding/json"
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// mendBudgetStarts puts the first day of every budget on that of a period, see budgeting.MendFirstDay. Every way
// into the app goes through it: opening the household, a restored copy, and a copy from another device.
// Which days periods begin on is a setting. When it cannot be read, nothing is known and nothing changes.
func mendBudgetStarts(ds Dataset) Dataset {
	grid, ok := BudgetGrid(ds)
	if !ok {
		return ds
	}
	ds.Budgets = slices.Clone(ds.Budgets)
	for i, b := range ds.Budgets {
		ds.Budgets[i] = budgeting.MendFirstDay(b, grid)
	}
	return ds
}

// BudgetGrid returns by which weeks the budgets of a household count, or false when nobody can read the setting.
func BudgetGrid(ds Dataset) (budgeting.Grid, bool) {
	p := prefs.Default()
	if raw := ds.SettingsKV["cashflux:prefs"]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return budgeting.Grid{}, false
		}
	}
	p = p.Normalize()
	grid := budgeting.Grid{WeekStart: p.WeekStartWeekday(), Payday: p.PayAnchor()}
	return grid, p.PayCycleAnchor == "" || !grid.Payday.IsZero()
}
