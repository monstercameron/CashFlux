// SPDX-License-Identifier: MIT

package lookback

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAskedDateRangeMatchesFullBook(t *testing.T) {
	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "buy-oct", AccountID: "chk", Date: time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC), Amount: money.New(-10000, "USD"), CategoryID: "shop"},
		{ID: "ref-nov", AccountID: "chk", Date: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(4000, "USD"), CategoryID: "shop"},
		{ID: "eur-nov", AccountID: "chk", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-2000, "EUR"), CategoryID: "food"},
		{ID: "gbp-nov", AccountID: "chk", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-1500, "GBP"), CategoryID: "food"},
		{ID: "split-nov", AccountID: "chk", Date: to, Amount: money.New(-5000, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "a", Amount: money.New(-3000, "USD")},
			{CategoryID: "b", Amount: money.New(-2000, "USD")},
		}},
		{ID: "xfer-nov", AccountID: "chk", TransferAccountID: "sav", Date: from, Amount: money.New(-5000, "USD")},
		{ID: "future", AccountID: "chk", Date: today.AddDate(0, 0, 5), Amount: money.New(-900, "USD"), CategoryID: "food"},
		{ID: "adj-1", AccountID: "chk", Date: from, Amount: money.New(100, "USD"), Source: domain.TxnSourceManual},
		{ID: "damaged", AccountID: "", Date: time.Time{}, Amount: money.Money{}},
	}
	links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy-oct", "ref-nov"}}}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}

	full, err := New(txns, links, rates, today, Asked{})
	if err != nil {
		t.Fatal(err)
	}
	ranged, err := New(txns, links, rates, today, Asked{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}

	p := Period{From: from, To: to}
	fullFlow, err := full.Flow(p)
	if err != nil {
		t.Fatal(err)
	}
	rangedFlow, err := ranged.Flow(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rangedFlow, fullFlow) {
		t.Fatalf("Flow differs:\nranged: %+v\nfull:   %+v", rangedFlow, fullFlow)
	}

	fullScope, err := full.Scope(p)
	if err != nil {
		t.Fatal(err)
	}
	rangedScope, err := ranged.Scope(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rangedScope, fullScope) {
		t.Fatalf("Scope differs:\nranged: %+v\nfull:   %+v", rangedScope, fullScope)
	}
}
