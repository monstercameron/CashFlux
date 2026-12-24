// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

var (
	openBudgetPlanNextMonthFn  func()
	openBudgetOverageExplainFn func()
)

// OpenBudgetPlanNextMonth opens the Plan next month dialog (#118/#120).
func OpenBudgetPlanNextMonth() {
	if openBudgetPlanNextMonthFn != nil {
		openBudgetPlanNextMonthFn()
	}
}

// OpenBudgetOverageExplain opens the Explain overage side panel (#119/#120).
func OpenBudgetOverageExplain() {
	if openBudgetOverageExplainFn != nil {
		openBudgetOverageExplainFn()
	}
}

// HandleBudgetsKey handles single-character keyboard shortcuts on /budgets:
// "/" focuses Filter budgets, "[" moves one month backward, "]" moves one
// month forward. Ignored when not on /budgets or when any dialog is open (#120).
func HandleBudgetsKey(key string) bool {
	action := budgetview.ClassifyBudgetsKey(key)
	if action == "" {
		return false
	}
	win := js.Global().Get("window")
	doc := js.Global().Get("document")
	if !win.Truthy() || !doc.Truthy() {
		return false
	}
	path := win.Get("location").Get("pathname").String()
	if !strings.HasSuffix(strings.TrimRight(path, "/"), "/budgets") {
		return false
	}
	if doc.Call("querySelector", `[role="dialog"]`).Truthy() {
		return false
	}
	switch action {
	case "focus-filter":
		el := doc.Call("querySelector", `[data-testid="budget-search"], .budlist-head input[type="search"], .budlist-head input`)
		if el.Truthy() {
			el.Call("focus")
			return true
		}
		return false
	case "prev-month":
		uistate.ShiftPeriod(-1)
		return true
	case "next-month":
		uistate.ShiftPeriod(1)
		return true
	}
	return false
}
