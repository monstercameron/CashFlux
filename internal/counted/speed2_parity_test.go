// SPDX-License-Identifier: MIT

package counted

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// refCount is the original Counter.Count implementation kept verbatim as the parity reference.
func refCount(t domain.Transaction, back map[string]money.Money, rates currency.Rates) (Entry, error) {
	entry := Entry{Kind: Counter{back: back}.kindOf(t), Own: t.Amount}
	lines := t.Splits
	if b, ok := back[t.ID]; ok {
		own, err := t.Amount.Add(b)
		if err != nil {
			return Entry{}, fmt.Errorf("counted: money back on %s: %w", t.ID, err)
		}
		entry.Own = own
		if t.HasSplits() {
			lines = txnlinks.ScaleSplits(lines, t.Amount.Amount, own.Amount)
		}
	}
	convert := func(m money.Money) (money.Money, error) { return rates.Convert(m, rates.Base) }
	if !t.HasSplits() || !domain.SplitsReconcile(entry.Own, lines) {
		value, err := convert(entry.Own)
		if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
			entry.Lines = []Line{{CategoryID: t.CategoryID, Own: entry.Own}}
			entry.NoRate = true
			return entry, nil
		}
		if err != nil {
			return Entry{}, fmt.Errorf("counted: convert %s: %w", t.ID, err)
		}
		entry.Value = value
		entry.Lines = []Line{{CategoryID: t.CategoryID, Own: entry.Own, Value: value}}
		return entry, nil
	}
	amounts := make([]money.Money, len(lines))
	entry.Lines = make([]Line, len(lines))
	for i, l := range lines {
		own := money.New(l.Amount.Amount, entry.Own.Currency)
		amounts[i] = own
		entry.Lines[i] = Line{CategoryID: l.CategoryID, Split: t.Splits[i], Own: own}
	}
	values, err := shares(amounts, convert)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		entry.NoRate = true
		return entry, nil
	}
	if err != nil {
		return Entry{}, fmt.Errorf("counted: convert %s: %w", t.ID, err)
	}
	entry.Value = money.Zero(rates.Base)
	for i, value := range values {
		entry.Lines[i].Value = value
		if entry.Value, err = entry.Value.Add(value); err != nil {
			return Entry{}, fmt.Errorf("counted: add up %s: %w", t.ID, err)
		}
	}
	return entry, nil
}

func refOf(e Entry, fits func(Line) bool) (Entry, bool, error) {
	part := e
	part.Lines = nil
	part.Own, part.Value = money.Zero(e.Own.Currency), money.Zero(e.Value.Currency)
	var err error
	for _, l := range e.Lines {
		if !fits(l) {
			continue
		}
		part.Lines = append(part.Lines, l)
		if part.Own, err = part.Own.Add(l.Own); err != nil {
			return Entry{}, false, fmt.Errorf("counted: add up lines: %w", err)
		}
		if e.NoRate {
			continue
		}
		if part.Value, err = part.Value.Add(l.Value); err != nil {
			return Entry{}, false, fmt.Errorf("counted: add up converted lines: %w", err)
		}
	}
	return part, len(part.Lines) > 0, nil
}

func TestCounterCountAndOfParity(t *testing.T) {
	zero, _ := money.NewRate(0, 1)
	r := currency.Rates{
		Base: "USD",
		Rates: map[string]money.Rate{
			"EUR": currency.Quotes(map[string]float64{"EUR": 1.085})["EUR"],
			"JPY": currency.Quotes(map[string]float64{"JPY": 0.0067})["JPY"],
			"KWD": currency.Quotes(map[string]float64{"KWD": 3.25})["KWD"],
			"BAD": zero,
		},
	}
	txns := []domain.Transaction{
		{ID: "usd-exp", CategoryID: "food", Amount: usd(-45_25)},
		{ID: "usd-inc", CategoryID: "pay", Amount: usd(2500_00)},
		{ID: "lower-cur", CategoryID: "food", Amount: money.New(-10_00, "eur")},
		{ID: "eur-exp", CategoryID: "travel", Amount: eur(-10_00)},
		{ID: "jpy-exp", CategoryID: "travel", Amount: money.New(-1500, "JPY")},
		{ID: "kwd-exp", CategoryID: "travel", Amount: money.New(-12345, "KWD")},
		{ID: "norate", CategoryID: "food", Amount: money.New(-50_00, "CHF")},
		{ID: "badrate", CategoryID: "food", Amount: money.New(-50_00, "BAD")},
		{ID: "transfer", TransferAccountID: "sav", Amount: usd(-500_00)},
		{ID: "excluded", ExcludeFromReports: true, Amount: usd(-90_00)},
		{ID: "checkpoint", BalanceCheckpointAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Amount: usd(100)},
		{ID: "refund-orig", CategoryID: "clothes", Amount: usd(-200_00)},
		{ID: "refund-back", CategoryID: "clothes", Amount: usd(75_00)},
		{ID: "money-back", CategoryID: "clothes", Amount: usd(35_00), MoneyBack: true},
		{ID: "money-back-linked", CategoryID: "clothes", Amount: usd(50_00), MoneyBack: true},
		{ID: "money-back-orig", CategoryID: "clothes", Amount: usd(-80_00)},
		{ID: "split-usd", Amount: usd(-120_00), Splits: []domain.CategorySplit{
			line("food", usd(-80_00)), line("home", usd(-40_00)),
		}},
		{ID: "split-eur", Amount: eur(-10_00), Splits: []domain.CategorySplit{
			line("a", eur(-3_33)), line("b", eur(-3_33)), line("c", eur(-3_34)),
		}},
		{ID: "split-jpy", Amount: money.New(-1000, "JPY"), Splits: []domain.CategorySplit{
			line("a", money.New(-333, "JPY")), line("b", money.New(-667, "JPY")),
		}},
		{ID: "split-norate", Amount: money.New(-100_00, "CHF"), Splits: []domain.CategorySplit{
			line("a", money.New(-60_00, "CHF")), line("b", money.New(-40_00, "CHF")),
		}},
		{ID: "split-refund-orig", Amount: usd(-120_00), Splits: []domain.CategorySplit{
			line("food", usd(-80_00)), line("home", usd(-40_00)),
		}},
		{ID: "split-refund-back", Amount: usd(30_00)},
		{ID: "split-unreconciled", CategoryID: "food", Amount: usd(-10_00), Splits: []domain.CategorySplit{
			line("home", usd(-9_00)),
		}},
		{ID: "overflow", CategoryID: "food", Amount: eur(math.MaxInt64)},
		{ID: "split-overflow", Amount: eur(math.MaxInt64), Splits: []domain.CategorySplit{
			line("a", eur(math.MaxInt64)),
		}},
	}
	links := []domain.TxnLink{
		refund("refund-orig", "refund-back", money.Money{}),
		refund("money-back-orig", "money-back-linked", money.Money{}),
		refund("split-refund-orig", "split-refund-back", money.Money{}),
	}
	rTwoDec := r
	rTwoDec.TwoDecimals = currency.OnceTwoDecimals()
	for _, tc := range []struct {
		name  string
		links []domain.TxnLink
		rates currency.Rates
	}{
		{"with-links", links, r},
		{"no-links", nil, r},
		{"two-decimals", links, rTwoDec},
		{"empty-base", nil, currency.Rates{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewWithLater(txns, tc.links, tc.rates)
			cloned := c.Clone()
			back := txnlinks.NetAdjustmentsAsOf(txns, tc.links, time.Time{})
			for _, tx := range txns {
				got, gotErr := c.Count(tx)
				gotClone, gotCloneErr := cloned.Count(tx)
				want, wantErr := refCount(tx, back, tc.rates)
				if (gotErr == nil) != (wantErr == nil) || !reflect.DeepEqual(got, want) {
					t.Fatalf("Count(%s) = (%+v, %v); want (%+v, %v)", tx.ID, got, gotErr, want, wantErr)
				}
				if (gotCloneErr == nil) != (wantErr == nil) || !reflect.DeepEqual(gotClone, want) {
					t.Fatalf("Clone.Count(%s) = (%+v, %v); want (%+v, %v)", tx.ID, gotClone, gotCloneErr, want, wantErr)
				}
				if gotErr != nil && gotErr.Error() != wantErr.Error() {
					t.Fatalf("Count(%s) err = %q; want %q", tx.ID, gotErr.Error(), wantErr.Error())
				}
				if gotErr != nil {
					continue
				}
				for _, pred := range []func(Line) bool{
					func(Line) bool { return true },
					func(Line) bool { return false },
					func(l Line) bool { return l.CategoryID == "food" || l.CategoryID == "a" },
				} {
					gp, gok, gerr := got.Of(pred)
					wp, wok, werr := refOf(want, pred)
					if (gerr == nil) != (werr == nil) || gok != wok || !reflect.DeepEqual(gp, wp) {
						t.Fatalf("Of(%s) = (%+v, %v, %v); want (%+v, %v, %v)", tx.ID, gp, gok, gerr, wp, wok, werr)
					}
				}
			}
		})
	}
}

func BenchmarkCounter3000(b *testing.B) {
	r := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.085, "JPY": 0.0067})}
	txns := make([]domain.Transaction, 3000)
	for i := range txns {
		t := domain.Transaction{ID: fmt.Sprintf("t-%04d", i), CategoryID: fmt.Sprintf("cat-%d", i%10), Amount: usd(int64(-1000 - i*7))}
		switch {
		case i%20 == 0:
			t.Amount = eur(int64(-1000 - i*5))
		case i%30 == 0:
			t.Amount = money.New(int64(-2000-i*3), "JPY")
		case i%25 == 0:
			half := t.Amount.Amount / 2
			t.Splits = []domain.CategorySplit{line("cat-0", usd(half)), line("cat-1", usd(t.Amount.Amount-half))}
		}
		txns[i] = t
	}
	c := NewWithLater(txns, nil, r)
	back := txnlinks.NetAdjustmentsAsOf(txns, nil, time.Time{})

	b.Run("old/Count+Of", func(b *testing.B) {
		b.ReportAllocs()
		var sum int64
		for b.Loop() {
			for _, t := range txns {
				e, err := refCount(t, back, r)
				if err != nil {
					b.Fatal(err)
				}
				if p, ok, err := refOf(e, func(l Line) bool { return l.CategoryID == "cat-0" }); err == nil && ok {
					sum += p.Value.Amount
				}
			}
		}
		_ = sum
	})
	b.Run("new/Count+Of", func(b *testing.B) {
		b.ReportAllocs()
		var sum int64
		for b.Loop() {
			for _, t := range txns {
				e, err := c.Count(t)
				if err != nil {
					b.Fatal(err)
				}
				if p, ok, err := e.Of(func(l Line) bool { return l.CategoryID == "cat-0" }); err == nil && ok {
					sum += p.Value.Amount
				}
			}
		}
		_ = sum
	})
	jpySplit := domain.Transaction{ID: "jpy-s", Amount: money.New(-1000, "JPY"), Splits: []domain.CategorySplit{
		line("cat-0", money.New(-333, "JPY")), line("cat-1", money.New(-667, "JPY")),
	}}
	b.Run("old/one-jpy-split", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := refCount(jpySplit, back, r); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("new/one-jpy-split", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := c.Count(jpySplit); err != nil {
				b.Fatal(err)
			}
		}
	})
}
