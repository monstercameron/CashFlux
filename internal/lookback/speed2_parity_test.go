// SPDX-License-Identifier: MIT

package lookback

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func refEntries(b *Book, p Period, side Side) []Entry {
	kind := counted.Spent
	if side == In {
		kind = counted.Income
	}
	var out []Entry
	for _, entry := range b.days(p.Until(b.today)) {
		if entry.Kind == kind && (!entry.Own.IsZero() || !entry.Value.IsZero()) {
			out = append(out, entry.entry())
		}
	}
	return out
}

// counts is what entries count for, without their transactions.
func counts(entries []Entry) []counted.Entry {
	out := make([]counted.Entry, len(entries))
	for i := range entries {
		out[i] = entries[i].Entry
	}
	return out
}

func refFlow(b *Book, p Period) (Flow, error) {
	var out Flow
	var err error
	if out.In, err = b.sum(counts(refEntries(b, p, In))); err != nil {
		return Flow{}, err
	}
	if out.Out, err = b.sum(counts(refEntries(b, p, Out))); err != nil {
		return Flow{}, err
	}
	if out.Kept.Amount, err = out.In.Amount.Sub(out.Out.Amount); err != nil {
		return Flow{}, fmt.Errorf("lookback: kept: %w", err)
	}
	out.Kept.Count, out.Kept.Entries = out.In.Count+out.Out.Count, out.In.Entries+out.Out.Entries
	out.Kept.NoRate = union(out.In.NoRate, out.Out.NoRate)
	return out, nil
}

func refRows(b *Book, p Period, side Side, by By) ([]Row, error) {
	rows := map[rowID]*Row{}
	for _, entry := range refEntries(b, p, side) {
		touched := map[rowID]bool{}
		add := func(id rowID, amount money.Money) error {
			row := rows[id]
			if row == nil {
				row = &Row{Key: id.key, NoRate: id.noRate, Amount: money.Zero(amount.Currency)}
				rows[id] = row
			}
			if !touched[id] {
				touched[id] = true
				row.Count++
			}
			var err error
			row.Amount, err = row.Amount.Add(amount)
			return err
		}
		if err := entry.share(by, add); err != nil {
			return nil, fmt.Errorf("lookback: rows: %w", err)
		}
	}
	out := make([]Row, 0, len(rows))
	for _, row := range rows {
		out = append(out, *row)
	}
	slices.SortFunc(out, func(a, b Row) int {
		return cmp.Or(cmp.Compare(a.NoRate, b.NoRate), cmp.Compare(b.Amount.Amount, a.Amount.Amount), cmp.Compare(a.Key, b.Key))
	})
	return out, nil
}

func refHabits(b *Book, p Period, first time.Time) (Habits, error) {
	entries := slices.DeleteFunc(refEntries(b, p, Out), func(e Entry) bool { return !e.IsPayment() })
	total, err := b.sum(counts(entries))
	if err != nil {
		return Habits{}, err
	}
	out := Habits{Average: money.Zero(b.base), Middle: money.Zero(b.base), NoRate: total.NoRate}
	for day := range out.Weekdays {
		out.Weekdays[day] = money.Zero(b.base)
	}
	paid := map[time.Time]bool{}
	var amounts []int64
	for _, entry := range entries {
		day := dateutil.CalendarDayUTC(entry.Transaction.Date)
		paid[day] = true
		if entry.NoRate {
			continue
		}
		amount, err := entry.Amount()
		if err != nil {
			return Habits{}, err
		}
		amounts = append(amounts, amount.Amount)
		on := &out.Weekdays[day.Weekday()]
		if *on, err = on.Add(amount); err != nil {
			return Habits{}, fmt.Errorf("lookback: weekdays: %w", err)
		}
	}
	seen := p.Until(b.today)
	if first = dateutil.CalendarDayUTC(first); seen.From.Before(first) {
		seen.From = first
	}
	out.Free = max(seen.Days(), 0) - len(paid)
	out.Count = len(amounts)
	if out.Count == 0 {
		return out, nil
	}
	if out.Average, err = total.Amount.MulDiv(1, int64(out.Count), money.RoundHalfAwayFromZero); err != nil {
		return Habits{}, fmt.Errorf("lookback: average: %w", err)
	}
	slices.Sort(amounts)
	out.Middle.Amount = amounts[(len(amounts)-1)/2]
	return out, nil
}

func TestVisitParityWithReference(t *testing.T) {
	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	txns := []domain.Transaction{
		{ID: "pay-1", AccountID: "chk", Date: d(2026, 5, 1), Amount: money.New(500000, "USD"), CategoryID: "salary"},
		{ID: "pay-2", AccountID: "chk", Date: d(2026, 5, 1), Amount: money.New(100000, "EUR"), CategoryID: "bonus"},
		{ID: "buy-1", AccountID: "chk", Date: d(2026, 4, 20), Amount: money.New(-10000, "USD"), CategoryID: "shop"},
		{ID: "ref-1", AccountID: "chk", Date: d(2026, 5, 5), Amount: money.New(4000, "USD"), CategoryID: "shop"},
		{ID: "buy-full", AccountID: "chk", Date: d(2026, 5, 6), Amount: money.New(-3000, "USD"), CategoryID: "shop"},
		{ID: "ref-full", AccountID: "chk", Date: d(2026, 5, 7), Amount: money.New(3000, "USD"), CategoryID: "shop"},
		{ID: "buy-over", AccountID: "chk", Date: d(2026, 5, 8), Amount: money.New(-2000, "USD"), CategoryID: "shop"},
		{ID: "ref-over", AccountID: "chk", Date: d(2026, 5, 9), Amount: money.New(5000, "USD"), CategoryID: "shop"},
		{ID: "split-1", AccountID: "chk", Date: d(2026, 5, 10), Amount: money.New(-9000, "USD"), Tags: []string{"trip", "work"}, Splits: []domain.CategorySplit{
			{CategoryID: "food", Amount: money.New(-5000, "USD"), MemberID: "ann"},
			{CategoryID: "travel", Amount: money.New(-4000, "USD"), MemberID: "bo"},
		}},
		{ID: "eur-out", AccountID: "chk", Date: d(2026, 5, 10), Amount: money.New(-2500, "EUR"), CategoryID: "food"},
		{ID: "jpy-norate", AccountID: "chk", Date: d(2026, 5, 12), Amount: money.New(-1000, "JPY"), CategoryID: "food"},
		{ID: "gbp-norate-in", AccountID: "chk", Date: d(2026, 5, 12), Amount: money.New(700, "GBP"), CategoryID: "bonus"},
		{ID: "xfer-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Date: d(2026, 5, 13), Amount: money.New(-20000, "USD")},
		{ID: "xfer-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Date: d(2026, 5, 13), Amount: money.New(20000, "USD")},
		{ID: "future-out", AccountID: "chk", Date: d(2026, 6, 25), Amount: money.New(-8888, "USD"), CategoryID: "food"},
		{ID: "damaged", AccountID: "chk", Date: time.Time{}, Amount: money.Money{}},
	}
	links := []domain.TxnLink{
		{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy-1", "ref-1"}},
		{ID: "l2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy-full", "ref-full"}},
		{ID: "l3", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy-over", "ref-over"}},
	}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	book, err := New(txns, links, rates, today, Asked{})
	if err != nil {
		t.Fatal(err)
	}
	periods := []struct {
		name string
		p    Period
	}{
		{"empty-old", Period{From: d(2020, 1, 1), To: d(2020, 1, 31)}},
		{"may", Period{From: d(2026, 5, 1), To: d(2026, 5, 31)}},
		{"apr-to-future", Period{From: d(2026, 4, 1), To: d(2026, 12, 31)}},
		{"single-day-ties", Period{From: d(2026, 5, 10), To: d(2026, 5, 10)}},
		{"only-future", Period{From: d(2026, 6, 20), To: d(2026, 6, 30)}},
	}
	groupers := []struct {
		name string
		by   By
	}{
		{"cat", ByCategory(func(id string) string { return id })},
		{"txn", ByTransaction()},
		{"tag", ByTag()},
		{"person", ByPerson(nil, nil)},
	}
	for _, tc := range periods {
		t.Run(tc.name, func(t *testing.T) {
			for _, side := range []Side{Out, In} {
				gotE := book.Entries(tc.p, side)
				wantE := refEntries(book, tc.p, side)
				if !reflect.DeepEqual(gotE, wantE) {
					t.Fatalf("Entries side=%d differ:\ngot:  %v\nwant: %v", side, len(gotE), len(wantE))
				}
			}
			gotF, err := book.Flow(tc.p)
			if err != nil {
				t.Fatal(err)
			}
			wantF, err := refFlow(book, tc.p)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gotF, wantF) {
				t.Fatalf("Flow differ:\ngot:  %+v\nwant: %+v", gotF, wantF)
			}
			for _, g := range groupers {
				for _, side := range []Side{Out, In} {
					gotR, err := book.Rows(tc.p, side, g.by)
					if err != nil {
						t.Fatal(err)
					}
					wantR, err := refRows(book, tc.p, side, g.by)
					if err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(gotR, wantR) {
						t.Fatalf("Rows %s side=%d differ:\ngot:  %+v\nwant: %+v", g.name, side, gotR, wantR)
					}
				}
			}
			gotH, err := book.Habits(tc.p, d(2026, 4, 20))
			if err != nil {
				t.Fatal(err)
			}
			wantH, err := refHabits(book, tc.p, d(2026, 4, 20))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gotH, wantH) {
				t.Fatalf("Habits differ:\ngot:  %+v\nwant: %+v", gotH, wantH)
			}
		})
	}
	_ = maps.Keys[map[string]bool]
}

// TestRowsDoNotDivideWhatGoesToOneRow counts what a payment costs that belongs to one row, as nearly all
// do. Reports asks for such rows several times, over every payment of the time shown.
func TestRowsDoNotDivideWhatGoesToOneRow(t *testing.T) {
	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	const payments = 2000
	txns := make([]domain.Transaction, payments)
	var total int64
	for i := range txns {
		total += int64(100 + i)
		txns[i] = domain.Transaction{ID: fmt.Sprint(i), AccountID: "chk", Date: today.AddDate(0, 0, -i%28), Amount: money.New(-int64(100+i), "USD"), CategoryID: "food"}
	}
	book, err := New(txns, nil, currency.Rates{Base: "USD"}, today, Asked{})
	if err != nil {
		t.Fatal(err)
	}
	p := Period{From: today.AddDate(0, 0, -30), To: today}
	by := ByCategory(func(id string) string { return id })
	var rows []Row
	allocs := testing.AllocsPerRun(3, func() {
		if rows, err = book.Rows(p, Out, by); err != nil {
			t.Fatal(err)
		}
	})
	if len(rows) != 1 || rows[0].Amount.Amount != total || rows[0].Count != payments {
		t.Fatalf("got %+v, want one row of %d", rows, total)
	}
	if allocs > payments*3/2 {
		t.Errorf("%.0f allocations for %d payments, want at most one for each and a few more", allocs, payments)
	}
}
