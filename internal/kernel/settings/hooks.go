// SPDX-License-Identifier: MIT

package settings

import "github.com/monstercameron/CashFlux/internal/kernel"

// Reactions returns the consequences this area adds to other areas' commands.
func Reactions() []kernel.Hook { return nil }

// Invariants returns the rules every command must leave intact.
func Invariants() []kernel.Hook {
	return []kernel.Hook{
		kernel.KeepOnUndo("settings.twoFields", []string{kernel.CustomFields.Table()}, twoFields),
		{Name: "settings.keepFields", Tables: []string{kernel.CustomFields.Table()}, Run: keepFields},
	}
}
