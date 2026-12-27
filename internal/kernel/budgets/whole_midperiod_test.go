// SPDX-License-Identifier: MIT

package budgets_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// Transportation begins on 16 December. Marcus's car payment of $620 went out on the 15th and Priya's of $480
// on the 17th: only Priya's is the budget's, for itself and for all budgets together.
func TestAllBudgetsTogetherLeaveOutWhatWasPaidBeforeABudgetBegan(t *testing.T) {
	december := func(day int) time.Time { return time.Date(2026, time.December, day, 0, 0, 0, 0, time.UTC) }
	paid := func(id, name, to string, day int, amount int64) []domain.Transaction {
		return []domain.Transaction{
			{ID: id, AccountID: "chk", TransferAccountID: to, Date: december(day), Desc: name, Payee: name, Amount: usd(-amount)},
			{ID: id + "-in", AccountID: to, TransferAccountID: "chk", Date: december(day), Desc: name, Payee: name, Amount: usd(amount)},
		}
	}
	for _, tt := range []struct {
		name               string
		transactions       []domain.Transaction
		paid, bills, spare int64
	}{
		// $1,300 for 16 of 31 days is $670.97, and Dining allows $300.
		{"both were paid", slices.Concat(paid("m", "Car payment (Marcus)", "car-m", 15, 62000), paid("p", "Car payment (Priya)", "car-p", 17, 48000)), 48000, 0, 49097},
		{"none was paid", nil, 0, 48000, 49097},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, api := seedCarPaymentHousehold(t, tt.transactions)
			do(t, f, func(tx *kernel.Tx) error {
				b, err := kernel.Require(tx, kernel.Budgets, "bud-transport")
				if err != nil {
					return err
				}
				b.EffectiveFrom, b.LimitHistory = december(16), map[string]int64{"2026-12-16": 130000}
				return kernel.Put(tx, kernel.Budgets, b)
			})
			got := page(t, api, budgets.View{From: december(1), To: december(31)})
			row := line(t, got, "bud-transport")
			if row.PaidByTransfer != usd(tt.paid) || row.BillsDue.Amount != usd(tt.bills) {
				t.Fatalf("Transportation: paid %v, bills %v, want %v and %v", row.PaidByTransfer, row.BillsDue.Amount, usd(tt.paid), usd(tt.bills))
			}
			if w := got.Whole; w.PaidByTransfer != usd(tt.paid) || w.Bills.Amount != usd(tt.bills) || w.PerDay != usd(tt.spare/6) {
				t.Errorf("all budgets: paid %v, bills %v, a day %v, want %v, %v and %v", w.PaidByTransfer, w.Bills.Amount, w.PerDay, usd(tt.paid), usd(tt.bills), usd(tt.spare/6))
			}
		})
	}
}
