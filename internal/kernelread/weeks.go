// SPDX-License-Identifier: MIT

package kernelread

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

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

// MoveBudgets moves what budgets have saved for single periods when days fall into other ones. Every
// command that saves another first day of the week or another payday calls it in the same commit:
// otherwise the amount of a week stays with a week that does not exist any more.
func MoveBudgets(tx *kernel.Tx, was, next prefs.Prefs) error {
	from, to := Grid(was), Grid(next)
	if from == to {
		return nil
	}
	budgets, err := kernel.List(tx, kernel.Budgets)
	if err != nil {
		return err
	}
	for _, budget := range budgets {
		moved, err := budgeting.ChangeGrid(budget, from, to)
		if err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Budgets, moved); err != nil {
			return err
		}
	}
	return nil
}
