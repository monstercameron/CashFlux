// SPDX-License-Identifier: MIT

package budgeting

import "github.com/monstercameron/CashFlux/internal/domain"

// CategoryIsNeed reports whether a spending category counts as a need in a
// 50/30/20 plan. An explicit Need/Want mark on the category wins over
// automatic classification; when unset, a category is a need if it has an
// active bill or is Fixed or NonMonthly (preserving flex budgeting untouched).
func CategoryIsNeed(c domain.Category, hasBill bool) bool {
	switch c.Need {
	case domain.NeedNeed:
		return true
	case domain.NeedWant:
		return false
	default:
		return hasBill || c.CategoryClass == domain.ClassFixed || c.CategoryClass == domain.ClassNonMonthly
	}
}
