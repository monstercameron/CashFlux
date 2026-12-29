// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestUndatedLast checks that damaged transactions without a date come last when sorting by day,
// in both ascending and descending order.
func TestUndatedLast(t *testing.T) {
	f, api := household(t)
	x := spent("undated", "Kiosk", "fun", day(9), 5_00)
	x.Date = time.Time{}
	kerneltest.Seed(t, f, kernel.Transactions, x)
	for _, down := range []bool{false, true} {
		ids := rowIDs(page(t, api, transactions.View{
			Time:  transactions.Time{Kind: transactions.AllDays},
			Table: true, Sort: transactions.SortDay, Down: down,
		}))
		if ids[len(ids)-1] != "undated" {
			t.Errorf("down %v: %v", down, ids)
		}
	}
}
