// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The rent was entered three times, and each due date takes one payment: those of March and of April. When the one
// of March is deleted, the third pays it. It lay unused, and Bills asked for March again.
func TestAnotherPaymentTakesThePlaceOfADeletedOne(t *testing.T) {
	now := utcOn(2026, 4, 4).Add(12 * time.Hour)
	h := rentHouse(t, &now, budgets.Simple)
	for i, day := range []int{24, 26, 27} {
		edited(t, h.Kernel, func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: []string{"first", "second", "third"}[i], AccountID: "checking", CategoryID: "home",
				Date: utcOn(2026, 3, day), Desc: "Rent", Payee: "Rent", Amount: money.New(-1200_00, "USD")})
		})
	}
	nothingOpen := func(when string) {
		t.Helper()
		if got := openRent(t, h, now); len(got) != 0 {
			t.Errorf("%s Bills asks for %v", when, got)
		}
	}
	nothingOpen("with three payments")
	receipt := edited(t, h.Kernel, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, "first")
		return err
	})
	nothingOpen("without the first payment")
	answered(h.Kernel.Undo(t.Context(), receipt))(t)
	nothingOpen("after Undo")
}
