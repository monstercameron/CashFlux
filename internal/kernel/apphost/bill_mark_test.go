// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package apphost_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// TestMarkPaidMatchesManualPaymentInOtherMonth (F4): entering a manual payment in an adjacent
// month (different payee) and marking the spread bill as paid must count $600, never $1,200.
func TestMarkPaidMatchesManualPaymentInOtherMonth(t *testing.T) {
	for _, off := range []int{-40, 0, 2, 10, 20} {
		for _, first := range []string{"payment", "mark"} {
			t.Run(fmt.Sprintf("%s_first/off=%d", first, off), func(t *testing.T) {
				l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
				l.calm = true
				l.spread("ins", 600_00, lifeYearly, on2026(3, 28))
				l.now = on2026(3, 28+off).Add(12 * time.Hour)
				mark := func() {
					if _, err := l.host.Recurring.MarkPaid(t.Context(), "recurring:ins", on2026(3, 28)); err != nil {
						t.Fatal(err)
					}
				}
				if first == "mark" {
					mark()
				}
				l.buys("p", "Allied Mutual", "Home", 600_00)
				if first != "mark" {
					mark()
				}
				l.now = on2026(6, 3).Add(12 * time.Hour)
				l.remove("ins")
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
