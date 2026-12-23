// SPDX-License-Identifier: MIT

package documents

import (
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// A line is filed by itself only when that is sure. Everything else is added without a category, and the
// review says beforehand how many those are.
func TestALineIsFiledOnlyWhenThatIsSure(t *testing.T) {
	h := newHome(t)
	kerneltest.Seed(t, h.Fixture, kernel.Rules, rules.Rule{ID: "r", Match: "gym", SetCategoryID: "home"})
	for i, category := range []string{"food", "food", "food", "food", "food", "home"} {
		name := "Bakery"
		if i > 2 {
			name = "Corner shop" // somebody filed it in two categories
		}
		h.typed(name+strconv.Itoa(i), on(time.May, i+1), name, -3_00)
		h.change(name+strconv.Itoa(i), func(x *domain.Transaction) { x.CategoryID, x.Reviewed = category, true })
	}
	r := h.read("june", "checking", "06/15/2026,BAKERY,-4.00\n06/16/2026,CORNER SHOP,-5.00\n06/17/2026,GYM,-30.00\n06/18/2026,BAKERY CAFE,-4.00\n06/19/2026,STARBUCKS,-6.00\n06/20/2026,BAKERY,4.00\n")
	got := map[string]string{}
	for _, l := range r.Lines.New {
		got[l.Day.Format("02")] = l.CategoryID
	}
	want := map[string]string{"15": "food", "16": "", "17": "home", "18": "", "19": "", "20": ""}
	for day, category := range want {
		if got[day] != category {
			t.Errorf("June %s is filed under %q, want %q", day, got[day], category)
		}
	}
	if len(got) != len(want) || r.NoCategory != 4 {
		t.Errorf("%d lines, %d said to need a category", len(got), r.NoCategory)
	}
	h.add("june")
	without := 0
	for _, x := range kerneltest.All(t, h.Fixture, kernel.Transactions) {
		if x.SourceDocID == "june" && x.CategoryID == "" {
			without++
		}
	}
	if without != r.NoCategory {
		t.Errorf("%d were added without a category, the review said %d", without, r.NoCategory)
	}
}

// Without a single category every line waits, and the import is not refused.
func TestAHouseholdWithoutCategoriesCanImport(t *testing.T) {
	h := newHome(t)
	h.ok(h.Kernel.Do(t.Context(), kernel.Command{Name: "test.empty", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, id := range []string{"food", "home"} {
			if _, err := kernel.Delete(tx, kernel.Categories, id); err != nil {
				return err
			}
		}
		return nil
	}}))
	if r := h.read("june", "checking", june); r.NoCategory != 4 {
		t.Errorf("%d lines need a category", r.NoCategory)
	}
	h.add("june")
	h.want(juneBooked...)
}
