// SPDX-License-Identifier: MIT

package counted

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCountMoneyBack(t *testing.T) {
	purchase := domain.Transaction{ID: "p1", CategoryID: "shop", Amount: usd(-100_00)}
	unlinked := domain.Transaction{ID: "mb1", CategoryID: "shop", Amount: usd(35_00), MoneyBack: true}
	splitMB := domain.Transaction{
		ID:        "mb-split",
		Amount:    usd(35_00),
		MoneyBack: true,
		Splits: []domain.CategorySplit{
			line("shop", usd(20_00)),
			line("home", usd(15_00)),
		},
	}
	linkedFull := domain.Transaction{ID: "mb-link", CategoryID: "shop", Amount: usd(35_00), MoneyBack: true}
	linkedOver := domain.Transaction{ID: "mb-over", CategoryID: "shop", Amount: usd(120_00), MoneyBack: true}
	foreign := domain.Transaction{ID: "mb-eur", CategoryID: "shop", Amount: eur(10_00), MoneyBack: true}
	noRate := domain.Transaction{ID: "mb-chf", CategoryID: "shop", Amount: money.New(50_00, "CHF"), MoneyBack: true}
	transfer := domain.Transaction{ID: "mb-tr", TransferAccountID: "sav", Amount: usd(35_00), MoneyBack: true}
	checkpoint := domain.Transaction{ID: "mb-cp", BalanceCheckpointAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Amount: usd(35_00), MoneyBack: true}
	hidden := domain.Transaction{ID: "mb-ex", CategoryID: "shop", Amount: usd(35_00), MoneyBack: true, ExcludeFromReports: true}

	t.Run("unlinked money back counts as Spent with positive value", func(t *testing.T) {
		c := NewWithLater([]domain.Transaction{purchase, unlinked}, nil, rates)
		got, err := c.Count(unlinked)
		if err != nil {
			t.Fatal(err)
		}
		if got.Kind != Spent || got.Value != usd(35_00) || got.Own != usd(35_00) || len(got.Lines) != 1 || got.Lines[0].CategoryID != "shop" {
			t.Fatalf("got %+v, want Spent +$35 in shop", got)
		}
	})

	t.Run("split money back attributes positive lines to each category", func(t *testing.T) {
		c := NewWithLater([]domain.Transaction{splitMB}, nil, rates)
		got, err := c.Count(splitMB)
		if err != nil {
			t.Fatal(err)
		}
		var vals []int64
		for _, l := range got.Lines {
			vals = append(vals, l.Value.Amount)
		}
		if got.Kind != Spent || got.Value != usd(35_00) || !slices.Equal(vals, []int64{20_00, 15_00}) {
			t.Fatalf("got %+v, want Spent [2000 1500]", got)
		}
	})

	t.Run("linked money back uses linked-refund rule and never counts twice", func(t *testing.T) {
		links := []domain.TxnLink{refund("p1", "mb-link", money.Money{})}
		c := NewWithLater([]domain.Transaction{purchase, linkedFull}, links, rates)
		p, err := c.Count(purchase)
		if err != nil {
			t.Fatal(err)
		}
		r, err := c.Count(linkedFull)
		if err != nil {
			t.Fatal(err)
		}
		if p.Kind != Spent || p.Value != usd(-65_00) {
			t.Fatalf("purchase = %+v, want Spent -$65", p)
		}
		if r.Kind != Income || r.Value != usd(0) {
			t.Fatalf("linked refund = %+v, want Income $0 (no double count)", r)
		}
	})

	t.Run("linked money back larger than purchase keeps excess as income under linked-refund rule", func(t *testing.T) {
		links := []domain.TxnLink{refund("p1", "mb-over", money.Money{})}
		c := NewWithLater([]domain.Transaction{purchase, linkedOver}, links, rates)
		p, err := c.Count(purchase)
		if err != nil {
			t.Fatal(err)
		}
		r, err := c.Count(linkedOver)
		if err != nil {
			t.Fatal(err)
		}
		if p.Kind != Spent || p.Value != usd(0) {
			t.Fatalf("purchase = %+v, want Spent $0", p)
		}
		if r.Kind != Income || r.Value != usd(20_00) {
			t.Fatalf("excess linked refund = %+v, want Income +$20", r)
		}
	})

	t.Run("foreign, missing rate, transfer, checkpoint, excluded", func(t *testing.T) {
		c := NewWithLater([]domain.Transaction{foreign, noRate, transfer, checkpoint, hidden}, nil, rates)
		if got, err := c.Count(foreign); err != nil || got.Kind != Spent || got.Value != usd(10_85) {
			t.Errorf("foreign = (%+v, %v), want Spent +$10.85", got, err)
		}
		if got, err := c.Count(noRate); err != nil || got.Kind != Spent || !got.NoRate {
			t.Errorf("noRate = (%+v, %v), want Spent NoRate=true", got, err)
		}
		if got, err := c.Count(transfer); err != nil || got.Kind != Moved {
			t.Errorf("transfer = (%+v, %v), want Moved", got, err)
		}
		if got, err := c.Count(checkpoint); err != nil || got.Kind != Nothing {
			t.Errorf("checkpoint = (%+v, %v), want Nothing", got, err)
		}
		if got, err := c.Count(hidden); err != nil || got.Kind != Nothing {
			t.Errorf("hidden = (%+v, %v), want Nothing", got, err)
		}
	})
}
