// SPDX-License-Identifier: MIT

package transactions_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestUsualMatchesShopYearList verifies that a shop's drawer summary (Usual) uses the same
// 12-calendar-month window, refund netting, and exclusion rules as opening the shop list.
func TestUsualMatchesShopYearList(t *testing.T) {
	t.Run("rolling year edge excluded from 12 calendar months", func(t *testing.T) {
		f, api := household(t)
		for i := range 12 {
			kerneltest.Seed(t, f, kernel.Transactions, spent(
				fmt.Sprintf("flix-%02d", i), "Flix", "fun",
				time.Date(2025, time.March+time.Month(i), 20, 0, 0, 0, 0, time.UTC), 10_00,
			))
		}
		d, err := api.Transaction(t.Context(), "flix-11")
		if err != nil {
			t.Fatal(err)
		}
		p := page(t, api, transactions.View{Shop: "Flix", Time: transactions.Time{Kind: transactions.Months, Months: 12}})
		if d.Usual.Count != p.Count || d.Usual.Listed != p.Count || d.Usual.Total != p.Answer.Spent.Amount {
			t.Errorf("drawer says %d (listed %d) and %v, shop list has %d and %v", d.Usual.Count, d.Usual.Listed, d.Usual.Total, p.Count, p.Answer.Spent.Amount)
		}
	})

	t.Run("linked refund, left-out, and multi-currency entries", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			extra      domain.Transaction
			refund     bool
			wantCount  int
			wantTotal  int64
			wantListed int
			wantList   int64
		}{
			{
				name:       "refund",
				extra:      spent("s4", "Kiosk", "fun", day(9), -4_00),
				refund:     true,
				wantCount:  3,
				wantTotal:  26_00,
				wantListed: 4,
				wantList:   26_00,
			},
			{
				name: "left out",
				extra: func() domain.Transaction {
					x := spent("s4", "Kiosk", "fun", day(9), 7_00)
					x.ExcludeFromReports = true
					return x
				}(),
				wantCount:  3,
				wantTotal:  30_00,
				wantListed: 4,
				wantList:   30_00,
			},
			{
				name: "euros",
				extra: func() domain.Transaction {
					x := spent("s4", "Kiosk", "fun", day(9), 7_00)
					x.AccountID, x.Amount.Currency = "euro", "EUR"
					return x
				}(),
				wantCount:  3,
				wantTotal:  30_00,
				wantListed: 0,
				wantList:   37_70,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f, api := household(t)
				for i := range 3 {
					kerneltest.Seed(t, f, kernel.Transactions, spent(fmt.Sprintf("s%d", i), "Kiosk", "fun", day(3+i), 10_00))
				}
				if tc.refund {
					kerneltest.Seed(t, f, kernel.TxnLinks, domain.RefundLink("s0", "s4", day(10)))
				}
				kerneltest.Seed(t, f, kernel.Transactions, tc.extra)
				d, err := api.Transaction(t.Context(), "s1")
				if err != nil {
					t.Fatal(err)
				}
				p := page(t, api, transactions.View{Shop: "Kiosk", Time: transactions.Time{Kind: transactions.Months, Months: 12}})
				if d.Usual.Count != tc.wantCount || d.Usual.Total != usd(tc.wantTotal) || d.Usual.Listed != tc.wantListed {
					t.Errorf("drawer usual = %d (listed %d) and %v, want %d (listed %d) and %v",
						d.Usual.Count, d.Usual.Listed, d.Usual.Total, tc.wantCount, tc.wantListed, usd(tc.wantTotal))
				}
				if p.Answer.Spent.Amount != usd(tc.wantList) {
					t.Errorf("list spent = %v, want %v", p.Answer.Spent.Amount, usd(tc.wantList))
				}
			})
		}
	})
}

// TestPurchaseComparedWithPurchasesBeforeRefunds checks that a purchase is compared against earlier
// purchase amounts before refunds, while Usual in the drawer stays net of refunds.
func TestPurchaseComparedWithPurchasesBeforeRefunds(t *testing.T) {
	f, api := household(t)
	for i := range 3 {
		buy, back := fmt.Sprint("buy", i), fmt.Sprint("back", i)
		kerneltest.Seed(t, f, kernel.Transactions, spent(buy, "Outfitter", "fun", day(1+i), 200_00), spent(back, "Outfitter", "fun", day(4+i), -160_00))
		kerneltest.Seed(t, f, kernel.TxnLinks, domain.RefundLink(buy, back, day(4+i)))
	}
	kerneltest.Seed(t, f, kernel.Transactions, spent("new", "Outfitter", "fun", day(12), 200_00))
	d, err := api.Transaction(t.Context(), "new")
	if err != nil {
		t.Fatal(err)
	}
	if d.Mark == transactions.MarkHigh || d.Times > 1 {
		t.Errorf("mark %q, %d times what is usual, want no mark", d.Mark, d.Times)
	}
	if d.Usual == nil || d.Usual.Total != usd(200_00+3*40_00) {
		t.Errorf("usual = %+v, want net total %v", d.Usual, usd(200_00+3*40_00))
	}
}
