// SPDX-License-Identifier: MIT

package budgetview

// ClassifyBudgetsKey maps a single-character Budgets keyboard shortcut to its
// action name ("focus-filter", "prev-month", "next-month"), or "" if unused (#120).
func ClassifyBudgetsKey(key string) string {
	switch key {
	case "/":
		return "focus-filter"
	case "[":
		return "prev-month"
	case "]":
		return "next-month"
	default:
		return ""
	}
}
