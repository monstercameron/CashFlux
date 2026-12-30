// SPDX-License-Identifier: MIT

package lookback

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func referenceFlow(b *Book, p Period) (Flow, error) {
	var out Flow
	var err error
	if out.In, err = b.sum(counts(b.Entries(p, In))); err != nil {
		return Flow{}, err
	}
	if out.Out, err = b.sum(counts(b.Entries(p, Out))); err != nil {
		return Flow{}, err
	}
	if out.Kept.Amount, err = out.In.Amount.Sub(out.Out.Amount); err != nil {
		return Flow{}, err
	}
	out.Kept.Count, out.Kept.Entries = out.In.Count+out.Out.Count, out.In.Entries+out.Out.Entries
	out.Kept.NoRate = union(out.In.NoRate, out.Out.NoRate)
	return out, nil
}

func TestFlowSinglePassMatchesReference(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.2})}
	txns := []domain.Transaction{
		{ID: "inc1", AccountID: "a1", Date: day(2), Amount: money.New(10000, "USD")},
		{ID: "inc-eur", AccountID: "a1", Date: day(2), Amount: money.New(5000, "EUR")},
		{ID: "exp1", AccountID: "a1", Date: day(5), Amount: money.New(-4000, "USD"), CategoryID: "food"},
		{ID: "ref1", AccountID: "a1", Date: day(6), Amount: money.New(1500, "USD"), CategoryID: "food"},
		{ID: "norate-in", AccountID: "a1", Date: day(7), Amount: money.New(2000, "CHF")},
		{ID: "norate-out", AccountID: "a1", Date: day(8), Amount: money.New(-3000, "GBP")},
		{ID: "tr1", AccountID: "a1", Date: day(9), Amount: money.New(-2000, "USD"), TransferAccountID: "a2"},
		{ID: "tr2", AccountID: "a2", Date: day(9), Amount: money.New(2000, "USD"), TransferAccountID: "a1"},
		{ID: "split", AccountID: "a1", Date: day(10), Amount: money.New(-1000, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "food", Amount: money.New(-600, "USD")},
			{CategoryID: "fun", Amount: money.New(-400, "USD")},
		}},
		{ID: "zero", AccountID: "a1", Date: day(11), Amount: money.Zero("USD")},
		{ID: "future", AccountID: "a1", Date: day(28), Amount: money.New(-99999, "USD")},
	}
	links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"exp1", "ref1"}}}
	b, err := New(txns, links, rates, day(22), Asked{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p := Period{From: day(1), To: day(31)}
	got, err := b.Flow(p)
	if err != nil {
		t.Fatalf("Flow: %v", err)
	}
	want, err := referenceFlow(b, p)
	if err != nil {
		t.Fatalf("referenceFlow: %v", err)
	}
	if got.In.Amount != want.In.Amount || got.In.Count != want.In.Count || got.In.Entries != want.In.Entries || !slices.Equal(got.In.NoRate, want.In.NoRate) ||
		got.Out.Amount != want.Out.Amount || got.Out.Count != want.Out.Count || got.Out.Entries != want.Out.Entries || !slices.Equal(got.Out.NoRate, want.Out.NoRate) ||
		got.Kept.Amount != want.Kept.Amount || got.Kept.Count != want.Kept.Count || got.Kept.Entries != want.Kept.Entries || !slices.Equal(got.Kept.NoRate, want.Kept.NoRate) {
		t.Fatalf("Flow mismatch:\n got %+v\nwant %+v", got, want)
	}
	_ = counted.Income
}
