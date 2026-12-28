// SPDX-License-Identifier: MIT

package orderimport

import (
	"math/big"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// FuzzOrders reads any text as the orders of a shop, pasted and as a table. Every order has a total that
// fits, and its items multiply without running over.
func FuzzOrders(f *testing.F) {
	for _, seed := range []string{
		"ORDER PLACED March 3, 2026\nTOTAL $12.50\nOrder # 1\nTea", "order placed\ntotal 99999999999999999999", "order placed 0000-00-00\ntotal 1\ntotal 2",
		"Order ID,Order Date,Total Owed,Unit Price,Quantity,Product Name\n1,2026-01-02,10.00,5.00,2,Tea",
		"Order ID,Order Date,Total Owed,Unit Price,Quantity,Product Name\n1,2026-01-02,999999999999.00,999999999999.00,999999999999999999,Tea",
		"Order ID,Total Owed,Quantity\n1,10.00,-5\n1,-10.00,0\n\"", "Order ID,Order ID\n,", "\xff\x00",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		pasted, _ := ParseOrdersPaste(text, "USD", currency.Units{})
		table, _, _ := ParseRetailCSV(text, "USD", currency.Units{})
		for _, order := range append(pasted, table...) {
			if order.TotalMinor < 0 || order.TotalMinor > money.MaxMinor {
				t.Errorf("%q: a total of %d", text, order.TotalMinor)
			}
			if day := order.Date; dateutil.Mistyped(day) {
				t.Errorf("%q: the day %s", text, day)
			}
			sum := new(big.Int)
			for _, item := range order.Items {
				quantity := int64(max(item.Qty, 1))
				sum.Add(sum, new(big.Int).Mul(big.NewInt(item.UnitMinor), big.NewInt(quantity)))
			}
			if !sum.IsInt64() || sum.Int64() != order.ItemsSubtotalMinor() {
				t.Errorf("%q: the items come to %s, and the order says %d", text, sum, order.ItemsSubtotalMinor())
			}
		}
	})
}
