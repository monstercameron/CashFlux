// SPDX-License-Identifier: MIT

package studio

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLimitedChartBoundedMatchesUnbounded(t *testing.T) {
	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}
	txns := []domain.Transaction{
		{ID: "old", AccountID: "chk", CategoryID: "food", Date: time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-5000, "USD")},
		// Expense inside window refunded AFTER window end (cross-period refund).
		{ID: "exp", AccountID: "chk", CategoryID: "food", Tags: []string{"trip"}, Date: time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-10000, "USD")},
		{ID: "ref-after", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(4000, "USD")},
		// Expense before window refunded inside window.
		{ID: "exp-before", AccountID: "chk", CategoryID: "food", Tags: []string{"trip"}, Date: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-8000, "USD")},
		{ID: "ref-in", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(3000, "USD")},
		// Unrated currency inside window.
		{ID: "jpy", AccountID: "chk", CategoryID: "food", Tags: []string{"trip"}, Date: time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC), Amount: money.New(-500, "JPY")},
		// Split + custom field inside window.
		{ID: "spl", AccountID: "chk", Date: time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC), Amount: money.New(-6000, "USD"),
			Custom: map[string]any{"project": "Side"},
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-4000, "USD")}, {CategoryID: "fun", Amount: money.New(-2000, "USD")}}},
		// Future date.
		{ID: "fut", AccountID: "chk", CategoryID: "food", Tags: []string{"trip"}, Date: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-2000, "USD")},
	}
	links := []domain.TxnLink{
		{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"exp", "ref-after"}},
		{ID: "l2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"exp-before", "ref-in"}},
	}
	m := &moment{
		now:      today,
		today:    today,
		rates:    rates,
		decimals: 2,
	}
	m.records.Data.Transactions = txns
	m.records.Data.Rates = rates
	m.records.Data.Categories = []domain.Category{{ID: "food", Name: "Food"}, {ID: "fun", Name: "Fun"}}
	m.records.Links = links
	months := m.months(3)
	for _, c := range []ChartOf{
		{Over: Spending, Months: 3, CategoryID: "food"},
		{Over: Spending, Months: 3, Tag: "trip"},
		{Over: Income, Months: 3, FieldKey: "project", FieldValue: "side"},
	} {
		gotDots, gotMiss, gotErr := m.limited(c, months)
		cats := m.below(c.CategoryID)
		book, err := lookback.New(txns, links, rates, today, lookback.Asked{
			Line: func(tx domain.Transaction, line counted.Line) bool {
				return (m.memberID == "" || tx.LineBelongsTo(line.Split, m.accounts()[tx.AccountID], m.memberID)) &&
					(cats == nil || cats[line.CategoryID]) && (c.Tag == "" || hasTag(tx, c.Tag)) &&
					(c.FieldKey == "" || strings.EqualFold(fieldValue(tx, c.FieldKey), c.FieldValue))
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		var wantDots []dot
		var wantMiss []string
		for _, month := range months {
			flow, err := book.Flow(month)
			if err != nil {
				t.Fatal(err)
			}
			sum := map[ChartKind]lookback.Sum{Spending: flow.Out, Income: flow.In, Left: flow.Kept}[c.Over]
			wantDots = append(wantDots, dot{day: month.To, first: m.amount(sum.Amount.Amount), ok: true, nought: sum.Count == 0})
			wantMiss = union(wantMiss, sum.NoRate)
		}
		if gotErr != nil || !reflect.DeepEqual(gotDots, wantDots) || !reflect.DeepEqual(gotMiss, wantMiss) {
			t.Errorf("%+v:\n  got:  %v %v %v\n  want: %v %v", c, gotDots, gotMiss, gotErr, wantDots, wantMiss)
		}
	}
	// What the moment keeps for the other tiles is all transactions, whatever was asked for first.
	whole, err := lookback.New(txns, links, rates, today, lookback.Asked{})
	if err != nil {
		t.Fatal(err)
	}
	always := lookback.Period{From: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)}
	for _, side := range []lookback.Side{lookback.Out, lookback.In} {
		if m.allLines == nil || !reflect.DeepEqual(m.allLines.Entries(always, side), whole.Entries(always, side)) {
			t.Error("a limited question changed what is kept of all transactions")
		}
	}
}
