// SPDX-License-Identifier: MIT

package schedulec

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestGroupMoneyBack(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.April, d, 0, 0, 0, 0, time.UTC) }
	cats := []domain.Category{
		{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true, TaxLine: "18"},
	}
	txns := []domain.Transaction{
		{ID: "buy", CategoryID: "office", Date: day(3), Amount: money.New(-200_00, "USD")},
		{ID: "back", CategoryID: "office", Date: day(5), Amount: money.New(35_00, "USD"), MoneyBack: true},
		{ID: "l-buy", CategoryID: "office", Date: day(6), Amount: money.New(-50_00, "USD")},
		{ID: "l-back", CategoryID: "office", Date: day(7), Amount: money.New(50_00, "USD"), MoneyBack: true},
		{ID: "norate", CategoryID: "office", Date: day(8), Amount: money.New(10_00, "CHF"), MoneyBack: true},
	}
	links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"l-buy", "l-back"}}}
	sum, err := Group(Input{
		Transactions: txns,
		Links:        links,
		Categories:   cats,
		From:         day(1),
		To:           time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC),
		Rates:        currency.Rates{Base: "USD"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 165_00 || len(sum.Rows) != 1 || sum.Rows[0].AmountMinor != 165_00 {
		t.Fatalf("sum = %+v, want Total=16500", sum)
	}
	if len(sum.NoRate) != 1 || sum.NoRate[0] != "CHF" {
		t.Fatalf("NoRate = %v, want [CHF]", sum.NoRate)
	}
}
