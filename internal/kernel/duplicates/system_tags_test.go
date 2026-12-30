// SPDX-License-Identifier: MIT

package duplicates_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
)

func TestCompareHidesSystemTags(t *testing.T) {
	_, api := household(t,
		with(typed("typed", 10), func(t *domain.Transaction) {
			t.CategoryID, t.Tags = "food", []string{domain.ReviewTag, "work"}
		}),
		with(filed("filed", 12), func(t *domain.Transaction) {
			t.CategoryID, t.Tags = "food", []string{domain.CardPaymentTag}
		}))
	c := compare(t, api, "typed")
	for _, line := range c.Lines {
		if line.Field != duplicates.FieldTags {
			continue
		}
		for _, v := range line.Values {
			for _, sys := range domain.SystemTags() {
				if slices.Contains(v.Names, sys) {
					t.Errorf("compare lines showed system tag %q: %+v", sys, line)
				}
			}
		}
	}
	for _, carried := range c.Carried {
		if carried.Kind == duplicates.CarriedTag && domain.IsSystemTag(carried.Value.Text) {
			t.Errorf("carried listed system tag %+v", carried)
		}
	}
	if !slices.ContainsFunc(c.Carried, func(k duplicates.Carried) bool { return k.Kind == duplicates.CarriedTag && k.Value.Text == "work" }) {
		t.Errorf("carried missing person tag work: %+v", c.Carried)
	}
}
