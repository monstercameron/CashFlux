// SPDX-License-Identifier: MIT

package smartengine

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/unusual"
)

func TestDetectRecentUnusualFindingsMatchesReference(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	since := dateutil.CalendarDayUTC(now).AddDate(0, 0, -30)
	d := func(daysAgo int) time.Time { return dateutil.CalendarDayUTC(now).AddDate(0, 0, -daysAgo) }

	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Currency: "USD", Class: domain.ClassAsset},
		{ID: "sav", Name: "Savings", Currency: "USD", Class: domain.ClassAsset},
		{ID: "card", Name: "Rewards Card", Currency: "USD", Class: domain.ClassLiability},
		{ID: "arch", Name: "Old", Currency: "USD", Class: domain.ClassAsset, Archived: true},
		{ID: "eur", Name: "Euro", Currency: "EUR", Class: domain.ClassAsset},
		{ID: "chf", Name: "Swiss", Currency: "CHF", Class: domain.ClassAsset},
	}
	var txns []domain.Transaction
	// Regular merchant baseline for spikes.
	for i := 1; i <= 10; i++ {
		txns = append(txns, domain.Transaction{ID: fmt.Sprintf("coffee-%d", i), AccountID: "chk", Date: d(45 + i*10), Payee: "Cafe", CategoryID: "food", Amount: money.New(-500, "USD")})
	}
	// Seasonal merchant: June in two prior years.
	txns = append(txns,
		domain.Transaction{ID: "season-2024", AccountID: "chk", Date: time.Date(2024, 6, 10, 0, 0, 0, 0, time.UTC), Payee: "Annual Club", CategoryID: "fun", Amount: money.New(-40000, "USD")},
		domain.Transaction{ID: "season-2025", AccountID: "chk", Date: time.Date(2025, 6, 10, 0, 0, 0, 0, time.UTC), Payee: "Annual Club", CategoryID: "fun", Amount: money.New(-40000, "USD")},
		domain.Transaction{ID: "season-2026", AccountID: "chk", Date: d(5), Payee: "Annual Club", CategoryID: "fun", Amount: money.New(-40000, "USD")},
	)
	// Recent spike, recent first-time large, refund, split, transfer, archived, multi-currency, no-rate, future, equal date, duplicate of old charge, debt payment.
	txns = append(txns,
		domain.Transaction{ID: "spike-now", AccountID: "chk", Date: d(3), Payee: "Cafe", CategoryID: "food", Amount: money.New(-15000, "USD")},
		domain.Transaction{ID: "first-big", AccountID: "chk", Date: d(4), Payee: "Brand New Store", CategoryID: "shop", Amount: money.New(-50000, "USD")},
		domain.Transaction{ID: "first-refunded", AccountID: "chk", Date: d(6), Payee: "Refunded Store", CategoryID: "shop", Amount: money.New(-45000, "USD")},
		domain.Transaction{ID: "first-refund", AccountID: "chk", Date: d(5), Payee: "Refunded Store", CategoryID: "shop", Amount: money.New(45000, "USD")},
		domain.Transaction{ID: "split-big", AccountID: "chk", Date: d(2), Payee: "Split Store", CategoryID: "shop", Amount: money.New(-60000, "USD"), Splits: []domain.CategorySplit{{CategoryID: "a", Amount: money.New(-30000, "USD")}, {CategoryID: "b", Amount: money.New(-30000, "USD")}}},
		domain.Transaction{ID: "xfer-out", AccountID: "chk", Date: d(2), Payee: "Transfer", TransferAccountID: "sav", Amount: money.New(-90000, "USD")},
		domain.Transaction{ID: "xfer-in", AccountID: "sav", Date: d(2), TransferAccountID: "chk", Amount: money.New(90000, "USD")},
		domain.Transaction{ID: "arch-big", AccountID: "arch", Date: d(5), Payee: "Archived Shop", CategoryID: "shop", Amount: money.New(-40000, "USD")},
		domain.Transaction{ID: "eur-big", AccountID: "eur", Date: d(4), Payee: "Euro Shop", CategoryID: "shop", Amount: money.New(-35000, "EUR")},
		domain.Transaction{ID: "chf-norate", AccountID: "chf", Date: d(4), Payee: "Swiss Shop", CategoryID: "shop", Amount: money.New(-80000, "CHF")},
		domain.Transaction{ID: "future-big", AccountID: "chk", Date: d(-5), Payee: "Future Shop", CategoryID: "shop", Amount: money.New(-90000, "USD")},
		domain.Transaction{ID: "dup-old", AccountID: "chk", Date: d(120), Payee: "Dup Shop", CategoryID: "shop", Amount: money.New(-30000, "USD")},
		domain.Transaction{ID: "dup-new", AccountID: "chk", Date: d(120), Payee: "Dup Shop", CategoryID: "shop", Amount: money.New(-30000, "USD")},
		domain.Transaction{ID: "debt-pay", AccountID: "chk", Date: d(3), Payee: "Rewards Card Payment", Amount: money.New(-50000, "USD")},
		domain.Transaction{ID: "debt-recv", AccountID: "card", Date: d(2), Payee: "Payment Thank You", Amount: money.New(50000, "USD")},
		domain.Transaction{ID: "old-first", AccountID: "chk", Date: d(90), Payee: "Old Big Shop", CategoryID: "shop", Amount: money.New(-60000, "USD")},
	)
	in := Input{
		Now:          now,
		Base:         "USD",
		Rates:        currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})},
		Accounts:     accounts,
		Transactions: txns,
	}
	full := DetectUnusualFindings(in)
	var want []unusual.Finding
	for _, f := range full {
		if f.Signal != unusual.Spike && f.Signal != unusual.FirstTimeMerchantLarge {
			continue
		}
		var txDate time.Time
		for _, tx := range txns {
			if tx.ID == f.TxnID {
				txDate = tx.Date
				break
			}
		}
		if !dateutil.CalendarDayUTC(txDate).Before(since) {
			want = append(want, f)
		}
	}
	got, _ := DetectRecentUnusualFindings(in, since)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectRecentUnusualFindings mismatch:\n got=%+v\nwant=%+v", got, want)
	}
}
