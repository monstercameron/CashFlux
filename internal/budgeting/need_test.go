// SPDX-License-Identifier: MIT

package budgeting

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestCategoryIsNeedMatchesProvedModel(t *testing.T) {
	marks := []domain.CategoryNeed{domain.NeedUnset, domain.NeedNeed, domain.NeedWant}
	classes := []domain.CategoryClass{"", domain.ClassFlex, domain.ClassFixed, domain.ClassNonMonthly}
	for _, mark := range marks {
		for _, class := range classes {
			for _, hasBill := range []bool{false, true} {
				c := domain.Category{Kind: domain.KindExpense, CategoryClass: class, Need: mark}
				got := CategoryIsNeed(c, hasBill)
				var want bool
				switch mark {
				case domain.NeedNeed:
					want = true
				case domain.NeedWant:
					want = false
				default:
					want = hasBill || class == domain.ClassFixed || class == domain.ClassNonMonthly
				}
				if got != want {
					t.Errorf("CategoryIsNeed(mark=%q, class=%q, hasBill=%v) = %v, want %v", mark, class, hasBill, got, want)
				}
			}
		}
	}
}
