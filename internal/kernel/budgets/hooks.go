// SPDX-License-Identifier: MIT

package budgets

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook {
	return []kernel.Hook{
		{Name: "budgets.goal-gone", Tables: []string{kernel.Goals.Table()}, Run: goalGone},
	}
}

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook { return nil }
