// SPDX-License-Identifier: MIT

package lookback

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestForEachMatchesEntries(t *testing.T) {
	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	d := func(daysAgo int) time.Time { return today.AddDate(0, 0, -daysAgo) }
	txns := []domain.Transaction{
		{ID: "e1", AccountID: "a", Date: d(10), CategoryID: "food", Amount: money.New(-2000, "USD")},
		{ID: "e2", AccountID: "a", Date: d(10), CategoryID: "food", Amount: money.New(-500, "EUR")},
		{ID: "r1", AccountID: "a", Date: d(8), CategoryID: "food", Amount: money.New(2000, "USD")},
		{ID: "i1", AccountID: "a", Date: d(5), CategoryID: "pay", Amount: money.New(100000, "USD")},
		{ID: "f1", AccountID: "a", Date: d(-3), CategoryID: "food", Amount: money.New(-999, "USD")},
	}
	links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"e1", "r1"}}}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.2})}
	book, err := New(txns, links, rates, today, Asked{})
	if err != nil {
		t.Fatal(err)
	}
	p := Period{From: d(30), To: today}
	for _, side := range []Side{Out, In} {
		want := book.Entries(p, side)
		var got []Entry
		if err := book.ForEach(p, side, func(e Entry) error {
			got = append(got, e)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("side %v:\n got=%+v\nwant=%+v", side, got, want)
		}
	}
	sentinel := errors.New("stop")
	if err := book.ForEach(p, Out, func(Entry) error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
}
