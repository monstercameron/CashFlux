// SPDX-License-Identifier: MIT

package counted

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

var rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.085, "JPY": 0.0067})}

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func eur(minor int64) money.Money { return money.New(minor, "EUR") }

func line(category string, amount money.Money) domain.CategorySplit {
	return domain.CategorySplit{CategoryID: category, Amount: amount}
}

func refund(purchase, back string, amount money.Money) domain.TxnLink {
	return domain.TxnLink{ID: purchase + back, Kind: domain.TxnLinkRefundPair, TxnIDs: []string{purchase, back}, Amount: amount}
}

func TestCount(t *testing.T) {
	jacket := domain.Transaction{ID: "jacket", CategoryID: "clothes", Amount: usd(-200_00)}
	back := domain.Transaction{ID: "back", CategoryID: "clothes", Amount: usd(200_00)}
	receipt := domain.Transaction{ID: "receipt", Amount: usd(-120_00), Splits: []domain.CategorySplit{
		line("food", usd(-80_00)), line("home", usd(-40_00))}}
	part := domain.Transaction{ID: "part", Amount: usd(30_00)}
	abroad := domain.Transaction{ID: "abroad", Amount: eur(-10_00), Splits: []domain.CategorySplit{
		line("a", eur(-3_33)), line("b", eur(-3_33)), line("c", eur(-3_34))}}
	hidden := domain.Transaction{ID: "hidden", Amount: usd(-90_00), ExcludeFromReports: true}
	moved := domain.Transaction{ID: "moved", Amount: usd(-500_00), TransferAccountID: "savings"}
	corrected := domain.Transaction{ID: "corrected", Amount: usd(70_00), BalanceCheckpointAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	odd := domain.Transaction{ID: "odd", CategoryID: "food", Amount: usd(-10_00), Splits: []domain.CategorySplit{line("home", usd(-9_00))}}
	unknown := domain.Transaction{ID: "unknown", CategoryID: "food", Amount: money.New(-50_00, "CHF")}
	type counts struct {
		kind   Kind
		value  int64
		lines  []int64
		noRate bool
	}
	for _, tt := range []struct {
		name  string
		txn   domain.Transaction
		links []domain.TxnLink
		want  counts
	}{
		{"a purchase", jacket, nil, counts{Spent, -200_00, []int64{-200_00}, false}},
		{"a refund without a link is income", back, nil, counts{Income, 200_00, []int64{200_00}, false}},
		{"a purchase that came back", jacket, []domain.TxnLink{refund("jacket", "back", money.Money{})}, counts{Spent, 0, []int64{0}, false}},
		{"its refund", back, []domain.TxnLink{refund("jacket", "back", money.Money{})}, counts{Income, 0, []int64{0}, false}},
		{"a quarter of a split came back", receipt, []domain.TxnLink{refund("receipt", "part", money.Money{})}, counts{Spent, -90_00, []int64{-60_00, -30_00}, false}},
		{"the parts of a foreign split are the whole", abroad, nil, counts{Spent, -10_85, []int64{-3_61, -3_62, -3_62}, false}},
		{"left out of reports", hidden, nil, counts{Nothing, -90_00, []int64{-90_00}, false}},
		{"a balance correction", corrected, nil, counts{Nothing, 70_00, []int64{70_00}, false}},
		{"a transfer", moved, nil, counts{Moved, -500_00, []int64{-500_00}, false}},
		{"parts that do not add up count as one", odd, nil, counts{Spent, -10_00, []int64{-10_00}, false}},
		{"no rate", unknown, nil, counts{Spent, 0, []int64{0}, true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := NewWithLater([]domain.Transaction{jacket, back, receipt, part, abroad}, tt.links, rates)
			got, err := c.Count(tt.txn)
			if err != nil {
				t.Fatal(err)
			}
			var lines []int64
			for _, l := range got.Lines {
				lines = append(lines, l.Value.Amount)
			}
			if got.Kind != tt.want.kind || got.Value.Amount != tt.want.value || !slices.Equal(lines, tt.want.lines) || got.NoRate != tt.want.noRate {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestOnlyTheLinesThatFit(t *testing.T) {
	c := NewWithLater(nil, nil, rates)
	entry, err := c.Count(domain.Transaction{ID: "receipt", Amount: usd(-120_00), Splits: []domain.CategorySplit{
		line("food", usd(-80_00)), line("home", usd(-50_00)), line("food", usd(10_00))}})
	if err != nil {
		t.Fatal(err)
	}
	food, ok, err := entry.Of(func(l Line) bool { return l.CategoryID == "food" })
	if err != nil || !ok || food.Value != usd(-70_00) || food.Own != usd(-70_00) || len(food.Lines) != 2 {
		t.Errorf("got %+v, %v, %v", food, ok, err)
	}
	if _, ok, _ := entry.Of(func(Line) bool { return false }); ok {
		t.Error("nothing fits, and yet it counts")
	}
}

func TestBack(t *testing.T) {
	all := []domain.Transaction{{ID: "a", Amount: usd(-50)}, {ID: "b", Amount: usd(20)}}
	c := NewWithLater(all, []domain.TxnLink{refund("a", "b", money.Money{})}, rates)
	if got, ok := c.Back("a"); !ok || got != usd(20) {
		t.Errorf("a: %v, %v", got, ok)
	}
	if got, ok := c.Back("b"); !ok || got != usd(20) {
		t.Errorf("b: %v, %v", got, ok)
	}
	if _, ok := c.Back("c"); ok {
		t.Error("c has nothing to do with it")
	}
}

func TestAmountsBeyondCountingAreAnError(t *testing.T) {
	c := NewWithLater(nil, nil, rates)
	if _, err := c.Count(domain.Transaction{ID: "x", Amount: eur(1<<63 - 1)}); err == nil {
		t.Error("an amount that does not fit was counted")
	}
}

// The numbers come from formal/lean/generate/Counted.lean.
func TestSharesMatchTheProof(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/counted-shares.tsv")
	if err != nil {
		t.Fatal(err)
	}
	numbers := func(text string) []int64 {
		var out []int64
		for _, field := range strings.Split(text, ",") {
			if field == "" {
				continue
			}
			n, err := strconv.ParseInt(field, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, n)
		}
		return out
	}
	for i, row := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		fields := strings.Split(strings.TrimSuffix(row, "\r"), "\t")
		rate, err := money.NewRate(numbers(fields[0])[0], numbers(fields[1])[0])
		if err != nil {
			t.Fatal(err)
		}
		var parts []money.Money
		for _, n := range numbers(fields[2]) {
			parts = append(parts, usd(n))
		}
		got, err := shares(parts, func(m money.Money) (money.Money, error) {
			amount, err := rate.Of(m.Amount, money.RoundHalfAwayFromZero)
			return usd(amount), err
		})
		if err != nil {
			t.Fatal(err)
		}
		var amounts []int64
		for _, m := range got {
			amounts = append(amounts, m.Amount)
		}
		if want := numbers(fields[3]); !slices.Equal(amounts, want) {
			t.Fatalf("line %d: got %v, want %v", i+1, amounts, want)
		}
	}
}

// The numbers come from formal/lean/generate/Counted.lean.
func TestKindOfMatchesTheProof(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/counted-kind.tsv")
	if err != nil {
		t.Fatal(err)
	}
	wantKind := map[string]Kind{"N": Nothing, "S": Spent, "I": Income, "M": Moved}
	for i, row := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		if row == "" {
			continue
		}
		fields := strings.Split(strings.TrimSuffix(row, "\r"), "\t")
		if len(fields) != 8 {
			t.Fatalf("line %d: got %d fields, want 8", i+1, len(fields))
		}
		amt, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		adj, err := strconv.ParseInt(fields[5], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		wantOwn, err := strconv.ParseInt(fields[7], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		tx := domain.Transaction{
			ID:                 "t",
			Amount:             usd(amt),
			ExcludeFromReports: fields[2] == "1",
			MoneyBack:          fields[4] == "1",
		}
		if fields[1] == "1" {
			tx.TransferAccountID = "sav"
		}
		if fields[3] == "1" {
			tx.BalanceCheckpointAt = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
		}
		c := Counter{rates: rates, base: "USD"}
		if adj != 0 {
			c.back = map[string]money.Money{"t": usd(adj)}
		}
		got, err := c.Count(tx)
		if err != nil {
			t.Fatalf("line %d: Count error: %v", i+1, err)
		}
		if got.Kind != wantKind[fields[6]] || got.Own.Amount != wantOwn {
			t.Fatalf("line %d: got (%v, %d), want (%v, %d)", i+1, got.Kind, got.Own.Amount, wantKind[fields[6]], wantOwn)
		}
	}
}
