// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Rent of $1,500 was paid once and is no repeating bill. On 18 March it was "about $1,092 over by the 31st" and on
// top of what needs a look. One payment is no pace, and neither are two on one day.
func TestOnePaymentIsNoPace(t *testing.T) {
	rent := limit("rent", 150000)
	for _, tt := range []struct {
		name     string
		days     []int // of the payments of $750
		bill     int64 // that is due on the 25th
		standing budgets.Standing
		by       int64
	}{
		{"one payment", []int{2}, 0, budgets.Fine, 0},
		{"two on one day", []int{2, 2}, 0, budgets.UsedUp, 0},
		{"on two days", []int{2, 3}, 0, budgets.HeadingOver, 109233},
		{"a bill that is due", []int{2}, 80000, budgets.ShortForBills, 5000},
		{"over already", []int{2, 2, 2}, 0, budgets.OverLimit, 75000},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := small(t, rent, limit("food", 50000))
			for i, day := range tt.days {
				kerneltest.Seed(t, f, kernel.Transactions, spend("rent"+string(rune('a'+i)), "rent", date(time.March, day), 75000))
			}
			if tt.bill > 0 {
				kerneltest.Seed(t, f, kernel.Recurring, due("rent", date(time.March, 25), tt.bill))
			}
			got := page(t, api, monthView(time.March, ""))
			row := line(t, got, "rent")
			if row.Standing != tt.standing || (row.By.Amount-tt.by)*(row.By.Amount-tt.by) > 4 {
				t.Errorf("rent is %s by %v, want %s by %d", row.Standing, row.By, tt.standing, tt.by)
			}
			// All budgets together expect the same: nothing more of what was spent once.
			spent, bills := got.Whole.Spent.Amount.Amount, got.Whole.Bills.Amount.Amount
			more := int64(200000) - got.Whole.EndsWith.Amount - spent - bills
			if goesOn := tt.standing == budgets.HeadingOver; goesOn != (more > 0) || !goesOn && more != 0 {
				t.Errorf("all budgets expect %d more to be spent: %+v", more, *got.Whole)
			}
			why, err := api.Why(t.Context(), "rent", date(time.March, 18))
			if err != nil {
				t.Fatal(err)
			}
			if tt.bill == 0 && (why.Reason == budgets.TooFast) != (tt.standing == budgets.HeadingOver) {
				t.Errorf("the reason is %q", why.Reason)
			}
		})
	}
}
