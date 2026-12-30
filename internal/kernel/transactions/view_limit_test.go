// SPDX-License-Identifier: MIT

package transactions_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestExactlyAtTheLimit checks that a saved view whose spending equals its limit is not reported as
// over it.
func TestExactlyAtTheLimit(t *testing.T) {
	f, api := household(t)
	spentNow := page(t, api, transactions.View{Search: "whole"}).Answer.Spent.Amount.Amount
	for more, want := range map[int64]bool{0: false, 1: false, -1: true} {
		f.Store.Write(t, "settingskv", "cashflux:saved-txn-views", fmt.Sprintf(`{"limit":%q}`, fmt.Sprintf(`{"id":"limit","name":"limit","criteria":{"text":"whole","periodPreset":"this-month"},"threshold":%d}`, spentNow+more)))
		var over bool
		for _, c := range page(t, api, transactions.View{}).Concerns {
			over = over || c.Kind == transactions.ConcernLimit
		}
		if over != want {
			t.Errorf("spent %d cents with a limit of %d: over is %v", spentNow, spentNow+more, over)
		}
	}
}
