// SPDX-License-Identifier: MIT

package lookback

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLookbackMoneyBack(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}
	april := Period{From: day(time.April, 1), To: day(time.April, 30)}
	march := Period{From: day(time.March, 1), To: day(time.March, 31)}

	t.Run("unlinked money back lowers spending on its own day and is not income", func(t *testing.T) {
		txns := []domain.Transaction{
			{ID: "pay", CategoryID: "salary", Date: day(time.April, 1), Amount: money.New(5000_00, "USD")},
			{ID: "buy", CategoryID: "shop", Date: day(time.April, 5), Amount: money.New(-100_00, "USD")},
			{ID: "back", CategoryID: "shop", Date: day(time.April, 12), Amount: money.New(35_00, "USD"), MoneyBack: true},
		}
		book, err := New(txns, nil, rates, day(time.April, 20), Asked{From: april.From, To: april.To})
		if err != nil {
			t.Fatal(err)
		}
		flow, err := book.Flow(april)
		if err != nil {
			t.Fatal(err)
		}
		if flow.In.Amount.Amount != 5000_00 || flow.Out.Amount.Amount != 65_00 || flow.Kept.Amount.Amount != 4935_00 {
			t.Fatalf("flow = %+v, want in=500000 out=6500 kept=493500", flow)
		}
		if flow.In.Count != 1 || flow.Out.Count != 1 || flow.Kept.Count != 2 || flow.Out.Entries != 2 || flow.Kept.Entries != 3 {
			t.Fatalf("flow = %+v, want one payment, money back and one that came in", flow)
		}
		rows, err := book.Rows(april, Out, ByCategory(func(id string) string { return id }))
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].Key != "shop" || rows[0].Amount.Amount != 65_00 {
			t.Fatalf("rows = %+v, want shop=6500", rows)
		}
	})

	t.Run("more money back than spent produces negative category spend and lowers total spending", func(t *testing.T) {
		txns := []domain.Transaction{
			{ID: "back", CategoryID: "shop", Date: day(time.April, 12), Amount: money.New(35_00, "USD"), MoneyBack: true},
		}
		book, err := New(txns, nil, rates, day(time.April, 20), Asked{From: april.From, To: april.To})
		if err != nil {
			t.Fatal(err)
		}
		flow, err := book.Flow(april)
		if err != nil {
			t.Fatal(err)
		}
		if flow.In.Amount.Amount != 0 || flow.Out.Amount.Amount != -35_00 || flow.Kept.Amount.Amount != 35_00 {
			t.Fatalf("flow = %+v, want in=0 out=-3500 kept=3500", flow)
		}
		rows, err := book.Rows(april, Out, ByCategory(func(id string) string { return id }))
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].Amount.Amount != -35_00 {
			t.Fatalf("rows = %+v, want shop=-3500", rows)
		}
		if shares, err := Shares(rows, flow.Out.Amount.Amount); err != nil || shares != nil {
			t.Fatalf("Shares with negative row = (%v, %v), want (nil, nil)", shares, err)
		}
	})

	t.Run("linked money back moves to purchase day and is never counted twice", func(t *testing.T) {
		txns := []domain.Transaction{
			{ID: "buy", CategoryID: "shop", Date: day(time.March, 28), Amount: money.New(-100_00, "USD")},
			{ID: "back", CategoryID: "shop", Date: day(time.April, 2), Amount: money.New(35_00, "USD"), MoneyBack: true},
		}
		links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "back"}}}
		book, err := New(txns, links, rates, day(time.April, 20), Asked{From: march.From, To: april.To})
		if err != nil {
			t.Fatal(err)
		}
		marFlow, err := book.Flow(march)
		if err != nil {
			t.Fatal(err)
		}
		aprFlow, err := book.Flow(april)
		if err != nil {
			t.Fatal(err)
		}
		if marFlow.Out.Amount.Amount != 65_00 || marFlow.In.Amount.Amount != 0 {
			t.Fatalf("march flow = %+v, want out=6500 in=0", marFlow)
		}
		if aprFlow.Out.Amount.Amount != 0 || aprFlow.In.Amount.Amount != 0 {
			t.Fatalf("april flow = %+v, want out=0 in=0", aprFlow)
		}
	})

	t.Run("missing exchange rate on money back marks Out.NoRate, not In.NoRate", func(t *testing.T) {
		txns := []domain.Transaction{
			{ID: "back", CategoryID: "shop", Date: day(time.April, 12), Amount: money.New(35_00, "CHF"), MoneyBack: true},
		}
		book, err := New(txns, nil, rates, day(time.April, 20), Asked{From: april.From, To: april.To})
		if err != nil {
			t.Fatal(err)
		}
		flow, err := book.Flow(april)
		if err != nil {
			t.Fatal(err)
		}
		if len(flow.In.NoRate) != 0 || len(flow.Out.NoRate) != 1 || flow.Out.NoRate[0] != "CHF" {
			t.Fatalf("noRate in=%v out=%v, want in=[] out=[CHF]", flow.In.NoRate, flow.Out.NoRate)
		}
	})

	t.Run("unlinked money back is excluded from Habits payments, average, middle, weekdays and spend-free days", func(t *testing.T) {
		txns := []domain.Transaction{
			{ID: "buy", CategoryID: "shop", Date: day(time.March, 10), Amount: money.New(-100_00, "USD")},
			{ID: "back", CategoryID: "shop", Date: day(time.March, 12), Amount: money.New(40_00, "USD"), MoneyBack: true},
		}
		book, err := New(txns, nil, rates, day(time.March, 20), Asked{})
		if err != nil {
			t.Fatal(err)
		}
		habits, err := book.Habits(march, day(time.March, 10))
		if err != nil {
			t.Fatal(err)
		}
		if habits.Count != 1 || habits.Average.Amount != 100_00 || habits.Middle.Amount != 100_00 || habits.Free != 10 {
			t.Fatalf("Habits = %+v, want Count=1 Average=10000 Middle=10000 Free=10", habits)
		}
		if habits.Weekdays[day(time.March, 12).Weekday()].Amount != 0 {
			t.Errorf("Weekday of money-back-only day = %v, want 0", habits.Weekdays[day(time.March, 12).Weekday()])
		}
	})
}
