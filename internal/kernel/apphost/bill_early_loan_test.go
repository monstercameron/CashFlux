// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package apphost_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

// TestEarlyYearlyLoanBillCountedOnce (F8): a loan with one yearly bill, not set aside, paid more
// than a month early must still count in the month it was paid instead of disappearing ($0).
func TestEarlyYearlyLoanBillCountedOnce(t *testing.T) {
	for _, onceSpread := range []bool{false, true} {
		for _, early := range []int{0, 5, 20, 35, 50, 75} {
			t.Run(fmt.Sprintf("once_spread=%v/early=%d", onceSpread, early), func(t *testing.T) {
				l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
				l.calm = true
				l.loanBill("car", "Food", 600_00, lifeYearly, on2026(6, 1), onceSpread)
				if onceSpread {
					l.on(2, 1)
					l.edit("car", "off", func(f *recurring.Form) { f.SetAside = false })
				}
				l.now = on2026(6, 1-early).Add(12 * time.Hour)
				l.pay("car", on2026(6, 1), 600_00)
				l.now = on2026(8, 3).Add(12 * time.Hour)
				l.remove("car")
				l.now = l.now.AddDate(0, 2, 0)
				var sum int64
				for _, g := range l.over(l.now) {
					sum += g.sum()
				}
				if sum != 600_00 {
					t.Fatalf("total counted %s, want $600.00", lifeDollars(sum))
				}
			})
		}
	}
}
