// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// With one amount for everyday spending, a payment is spent on its day too.
func TestEverydaySpendingLeavesOutWhatIsDatedAhead(t *testing.T) {
	f, api := small(t, limit("food", 50000))
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(50000), ForGood: true}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, spend("today", "food", date(time.March, 18), 10000), spend("ahead", "food", date(time.March, 19), 5000))
	for day, want := range map[int]int64{18: 10000, 19: 15000} {
		f.Clock.Set(date(time.March, day).Add(12 * time.Hour))
		if pool := page(t, api, monthView(time.March, "")).Pool; pool.Spent != usd(want) || pool.Left != usd(50000-want) {
			t.Errorf("on the %dth: spent %v, left %v, want %v", day, pool.Spent, pool.Left, usd(want))
		}
	}
}
