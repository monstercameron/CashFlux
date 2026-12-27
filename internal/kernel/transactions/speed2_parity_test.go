// SPDX-License-Identifier: MIT

package transactions

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestSpeed2SumMatchesLookback(t *testing.T) {
	today := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.085})}
	all := []domain.Transaction{
		{ID: "spend", Date: today.AddDate(0, 0, -2), AccountID: "chk", CategoryID: "food", Amount: money.New(-5000, "USD")},
		{ID: "income", Date: today.AddDate(0, 0, -3), AccountID: "chk", CategoryID: "pay", Amount: money.New(120000, "USD")},
		{ID: "jacket", Date: today.AddDate(0, 0, -5), AccountID: "chk", CategoryID: "clothes", Amount: money.New(-20000, "USD")},
		{ID: "refund", Date: today.AddDate(0, 0, -1), AccountID: "chk", CategoryID: "clothes", Amount: money.New(20000, "USD")},
		{ID: "part-buy", Date: today.AddDate(0, 0, -6), AccountID: "chk", CategoryID: "clothes", Amount: money.New(-10000, "USD")},
		{ID: "part-ref", Date: today.AddDate(0, 0, -2), AccountID: "chk", CategoryID: "clothes", Amount: money.New(12000, "USD")},
		{ID: "xfer-out", Date: today.AddDate(0, 0, -2), AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Amount: money.New(-50000, "USD")},
		{ID: "xfer-in", Date: today.AddDate(0, 0, -2), AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Amount: money.New(50000, "USD")},
		{ID: "eur-split", Date: today.AddDate(0, 0, -2), AccountID: "eur", Amount: money.New(-1000, "EUR"), Splits: []domain.CategorySplit{
			{CategoryID: "food", Amount: money.New(-333, "EUR")},
			{CategoryID: "other", Amount: money.New(-667, "EUR")},
		}},
		{ID: "norate", Date: today.AddDate(0, 0, -2), AccountID: "jpy", CategoryID: "food", Amount: money.New(-500, "JPY")},
		{ID: "future", Date: today.AddDate(0, 0, 10), AccountID: "chk", CategoryID: "food", Amount: money.New(-9999, "USD")},
		{ID: "excl", Date: today.AddDate(0, 0, -2), AccountID: "chk", CategoryID: "food", Amount: money.New(-4000, "USD"), ExcludeFromReports: true},
		{ID: "cp", Date: today.AddDate(0, 0, -2), AccountID: "chk", BalanceCheckpointAt: today, Amount: money.New(-1000, "USD")},
	}
	links := []domain.TxnLink{
		{ID: "r1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"jacket", "refund"}},
		{ID: "r2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"part-buy", "part-ref"}},
	}
	fx := kerneltest.New(t)
	fx.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: rates.Rates})
	counter := counted.NewWithLater(all, links, rates)
	_, err := kernel.Query(t.Context(), fx.Kernel, func(r kernel.Reader) (struct{}, error) {
		b := &books{r: r, today: today, rates: rates, all: all, allLoaded: true, links: links, counter: counter, hasCounter: true, entries: map[string]counted.Entry{}}
		for _, catFilter := range []bool{false, true} {
			f := &filter{b: b}
			if catFilter {
				f.categories = map[string]bool{"food": true}
			}
			var hits []hit
			listed := map[string]bool{}
			for _, tx := range all {
				e, err := b.count(tx)
				if err != nil {
					t.Fatal(err)
				}
				h := hit{Transaction: tx, entry: e}
				if f.byLine() {
					part, ok, err := e.Of(func(l counted.Line) bool { return f.categories[l.CategoryID] })
					if err != nil {
						t.Fatal(err)
					}
					if !ok {
						continue
					}
					h.entry = part
				}
				listed[tx.ID] = true
				hits = append(hits, h)
			}
			var got Answer
			if err := f.sum(&got, hits); err != nil {
				t.Fatal(err)
			}
			book, err := lookback.New(all, links, rates, today, lookback.Asked{Line: func(tx domain.Transaction, l counted.Line) bool {
				return listed[tx.ID] && (!f.byLine() || f.categories[l.CategoryID])
			}})
			if err != nil {
				t.Fatal(err)
			}
			flow, err := book.Flow(lookback.Period{To: today})
			if err != nil {
				t.Fatal(err)
			}
			want := Answer{In: kernel.Total{Amount: flow.In.Amount, Missing: flow.In.NoRate}}
			neg, _ := flow.Out.Amount.NegChecked()
			_ = want.spend(kernel.Total{Amount: neg, Missing: flow.Out.NoRate})
			if !reflect.DeepEqual(got.In, want.In) || !reflect.DeepEqual(got.Spent, want.Spent) || !reflect.DeepEqual(got.Back, want.Back) {
				t.Fatalf("catFilter=%v mismatch:\ngot:  In=%+v Spent=%+v Back=%+v\nwant: In=%+v Spent=%+v Back=%+v",
					catFilter, got.In, got.Spent, got.Back, want.In, want.Spent, want.Back)
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
