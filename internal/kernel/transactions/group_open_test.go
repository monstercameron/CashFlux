// SPDX-License-Identifier: MIT

package transactions_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func groupByID(t *testing.T, p transactions.Page, id string) transactions.Group {
	t.Helper()
	for _, g := range p.Groups {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("no group %q in %+v", id, p.Groups)
	return transactions.Group{}
}

// TestGroupOpenCountMatchesFilter verifies that Group.OpenCount matches the exact set opened by
// filtering on the group: categories include subcategories, accounts include arriving transfers,
// and shops match their own group count.
func TestGroupOpenCountMatchesFilter(t *testing.T) {
	t.Run("category with subcategory", func(t *testing.T) {
		f, api := household(t)
		for i := range 11 {
			kerneltest.Seed(t, f, kernel.Transactions, spent(fmt.Sprintf("snack-%02d", i), "Kiosk", "food", day(1+i), 1_00))
		}
		g := groupByID(t, page(t, api, transactions.View{By: transactions.ByCategory}), "food")
		all := page(t, api, transactions.View{CategoryIDs: []string{"food"}})
		if g.OpenCount != all.Count {
			t.Errorf("food group OpenCount = %d, filter Count = %d", g.OpenCount, all.Count)
		}
		if g.OpenCount == g.Count {
			t.Errorf("expected food group OpenCount (%d) to differ from direct Count (%d)", g.OpenCount, g.Count)
		}
	})

	t.Run("account with arriving transfer", func(t *testing.T) {
		f, api := household(t)
		for i := range 11 {
			s := spent(fmt.Sprintf("fee-%02d", i), "Bank", "fun", day(1+i), 1_00)
			s.AccountID = "savings"
			kerneltest.Seed(t, f, kernel.Transactions, s)
		}
		g := groupByID(t, page(t, api, transactions.View{By: transactions.ByAccount}), "savings")
		all := page(t, api, transactions.View{AccountIDs: []string{"savings"}})
		if g.OpenCount != all.Count {
			t.Errorf("savings group OpenCount = %d, filter Count = %d", g.OpenCount, all.Count)
		}
		if g.OpenCount == g.Count {
			t.Errorf("expected savings group OpenCount (%d) to differ from group Count (%d)", g.OpenCount, g.Count)
		}
	})

	t.Run("shop keeps same count", func(t *testing.T) {
		f, api := household(t)
		for i := range 11 {
			kerneltest.Seed(t, f, kernel.Transactions, spent(fmt.Sprintf("k-%02d", i), "Kiosk", "fun", day(1+i), 1_00))
		}
		g := groupByID(t, page(t, api, transactions.View{By: transactions.ByShop}), "kiosk")
		all := page(t, api, transactions.View{Shop: "kiosk"})
		if g.OpenCount != g.Count || g.OpenCount != all.Count {
			t.Errorf("kiosk group Count=%d OpenCount=%d, filter Count=%d", g.Count, g.OpenCount, all.Count)
		}
	})
}
