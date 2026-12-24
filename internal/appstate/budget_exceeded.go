// SPDX-License-Identifier: MIT

package appstate

import "github.com/monstercameron/CashFlux/internal/workflow"

// watchesBudgetExceeded reports whether any automation waits for a budget to go over its limit.
func (a *App) watchesBudgetExceeded() bool {
	for _, flow := range a.Workflows() {
		if flow.Enabled && flow.Trigger.Kind == workflow.TriggerBudgetExceeded {
			return true
		}
	}
	return false
}
