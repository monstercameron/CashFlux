// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Budgets says "$50.00 short for bills" and "$X over by the 31st". Home must not say that all budgets are on track.
func TestHomeSaysNotOnTrackWhenBudgetsNeedALook(t *testing.T) {
	for _, tt := range []struct {
		name string
		days []int
		bill int64
	}{{"short for bills", []int{2}, 80000}, {"heading over", []int{2, 3}, 0}} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := small(t, limit("rent", 150000), limit("food", 50000))
			for i, day := range tt.days {
				kerneltest.Seed(t, f, kernel.Transactions, spend("rent"+string(rune('a'+i)), "rent", date(time.March, day), 75000/int64(len(tt.days))))
			}
			if tt.bill == 0 {
				kerneltest.Seed(t, f, kernel.Transactions, spend("more", "rent", date(time.March, 4), 35000))
			}
			if tt.bill > 0 {
				kerneltest.Seed(t, f, kernel.Recurring, due("rent", date(time.March, 25), tt.bill))
			}
			row := line(t, page(t, api, monthView(time.March, "")), "rent")
			home, err := dashboard.New(f.Kernel).Page(t.Context(), dashboard.View{})
			if err != nil {
				t.Fatal(err)
			}
			b := home.Tiles.Budgets
			t.Logf("Budgets: %s by %v (%s). Home: %d over, %d look, %d near, %d fine of %d", row.Standing, row.By, row.Group(), b.Over, b.Look, b.Near, b.Fine, b.Total)
			if row.Group() == budgets.NeedsLook && b.Fine == b.Total {
				t.Errorf("Budgets: %s by %v; Home: all %d are on track", row.Standing, row.By, b.Total)
			}
			if b.Look != 1 || b.Fine != 1 {
				t.Errorf("Home: got %d look, %d fine; want 1 look, 1 fine", b.Look, b.Fine)
			}
		})
	}
}
