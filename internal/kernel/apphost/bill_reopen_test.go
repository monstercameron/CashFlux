// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package apphost_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// TestDeletedBookedPaymentReopensAndBalances (F3): when a payment booked by Pay is deleted,
// the due date reopens so paying again counts only the difference, and cancelling frees the fund.
func TestDeletedBookedPaymentReopensAndBalances(t *testing.T) {
	const jan, feb, mar, apr = time.January, time.February, time.March, time.April
	dropAmount := func(l *billLife, minor int64) {
		l.t.Helper()
		all, err := kernel.Query(l.t.Context(), l.host.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
			return kernel.List(r, kernel.Transactions)
		})
		l.ok(kernel.Receipt{}, err)
		for _, x := range all {
			if x.Amount.Amount == -minor {
				refs, err := l.host.Transactions.Refs(l.t.Context(), []string{x.ID})
				l.ok(kernel.Receipt{}, err)
				l.ok(l.host.Transactions.Remove(l.t.Context(), refs))
				return
			}
		}
		l.t.Fatalf("no payment of %d", minor)
	}
	totalAfterRemove := func(l *billLife, id string) int64 {
		l.t.Helper()
		l.calm = true
		l.remove(id)
		l.now = l.now.AddDate(0, 2, 0)
		var sum int64
		for _, g := range l.over(l.now) {
			sum += g.sum()
		}
		return sum
	}

	t.Run("paid, bounced, repaid higher", func(t *testing.T) {
		l := openLife(t, on2026(jan, 2), budgets.ZeroBased, budgets.Monthly)
		l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
		l.on(feb, 28)
		l.pay("ins", on2026(feb, 28), 600_00)
		l.on(mar, 10)
		l.calm = true
		dropAmount(l, 600_00)
		l.on(mar, 15)
		l.pay("ins", on2026(feb, 28), 620_00)
		l.on(apr, 3)
		if got, want := l.month("Home", feb), (gone{0, 300_00, 0}); got != want {
			t.Errorf("Feb = %s, want %s", got, want)
		}
		if got, want := l.month("Home", mar), (gone{20_00, 50_00, 0}); got != want {
			t.Errorf("Mar = %s, want %s", got, want)
		}
		if sum := totalAfterRemove(l, "ins"); sum != 620_00 {
			t.Errorf("total = %s, want $620.00", lifeDollars(sum))
		}
	})

	t.Run("paid, cancelled, bounced", func(t *testing.T) {
		l := openLife(t, on2026(jan, 2), budgets.ZeroBased, budgets.Monthly)
		l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
		l.on(feb, 28)
		l.pay("ins", on2026(feb, 28), 600_00)
		l.on(mar, 3)
		l.cancel("ins")
		l.on(mar, 5)
		l.calm = true
		dropAmount(l, 600_00)
		l.on(apr, 3)
		if sum := totalAfterRemove(l, "ins"); sum != 0 {
			t.Errorf("total = %s, want $0.00", lifeDollars(sum))
		}
	})

	t.Run("paid early, cancelled, bounced", func(t *testing.T) {
		l := openLife(t, on2026(jan, 2), budgets.ZeroBased, budgets.Monthly)
		l.spread("ins", 600_00, lifeYearly, on2026(apr, 2))
		l.on(mar, 30)
		l.pay("ins", on2026(apr, 2), 600_00)
		l.on(apr, 1)
		l.cancel("ins")
		l.on(apr, 3)
		l.calm = true
		dropAmount(l, 600_00)
		l.on(time.May, 3)
		if sum := totalAfterRemove(l, "ins"); sum != 0 {
			t.Errorf("total = %s, want $0.00", lifeDollars(sum))
		}
	})
}
