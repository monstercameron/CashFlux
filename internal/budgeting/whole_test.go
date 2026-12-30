// SPDX-License-Identifier: MIT

package budgeting

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func splitIn(code string, amounts ...int64) domain.Transaction {
	t := domain.Transaction{ID: "t", CategoryID: "own", Amount: money.New(0, code), Date: time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)}
	for i, amount := range amounts {
		t.Amount.Amount += amount
		t.Splits = append(t.Splits, domain.CategorySplit{CategoryID: string(rune('a' + i)), Amount: money.New(amount, code)})
	}
	return t
}

// Converted one by one, the three lines come to 9 cents and the receipt to 10.
func TestTheLinesOfAReceiptAddUpToIt(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})} // float: the household's own rate
	receipt := splitIn("EUR", -3, -3, -3)
	budgets := []domain.Budget{{CategoryID: "a"}, {CategoryID: "b"}, {CategoryID: "c"}}
	var sum int64
	for _, b := range budgets {
		b.Limit = money.New(100, "USD")
		spent, err := Spent(b, NewNettedLedger([]domain.Transaction{receipt}), receipt.Date, receipt.Date.AddDate(0, 0, 1), rates)
		if err != nil {
			t.Fatal(err)
		}
		sum += spent.Amount
	}
	if sum != 10 {
		t.Errorf("the budgets have %d of a receipt of 10", sum)
	}
}

// Package counted has the rule that is proved in formal/lean/CashFlux/Counted.lean.
func TestWholeInFollowsTheRuleOfEveryPage(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 0.5 + random.Float64()})} // float: the household's own rate
		receipt := splitIn("EUR", -random.Int64N(900), 300-random.Int64N(900), -random.Int64N(9), -random.Int64N(9000)-1000)
		want, err := counted.NewWithLater(nil, nil, rates).Count(receipt)
		if err != nil {
			t.Fatal(err)
		}
		got := WholeIn(receipt, rates, "USD")
		if got.Amount != want.Value {
			t.Fatalf("%v became %v, want %v", receipt.Amount, got.Amount, want.Value)
		}
		for i, line := range want.Lines {
			if got.Splits[i].Amount != line.Value {
				t.Fatalf("line %d of %v became %v, want %v", i, receipt.Splits, got.Splits[i].Amount, line.Value)
			}
		}
	}
}

func TestWholeInLeavesTheRestAlone(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})} // float: the household's own rate
	loose, mixed := splitIn("EUR", -3, -4), splitIn("EUR", -3, -4)
	loose.Amount.Amount--
	mixed.Splits[0].Amount.Currency = "USD"
	for name, payment := range map[string]domain.Transaction{
		"no lines": {Amount: money.New(-7, "EUR")}, "its own currency": splitIn("USD", -3, -4),
		"no rate": splitIn("JPY", -3, -4), "lines that do not add up": loose, "mixed currencies": mixed,
	} {
		if got := WholeIn(payment, rates, "USD"); got.Amount != payment.Amount || len(got.Splits) != len(payment.Splits) {
			t.Errorf("%s: became %+v", name, got)
		}
	}
}

func TestTheLedgerCountsWhatEveryPageCounts(t *testing.T) {
	correction, loose := splitIn("USD"), splitIn("USD", -3, -4)
	correction.Amount, correction.BalanceCheckpointAt = money.New(-500, "USD"), correction.Date
	loose.Amount.Amount = -9
	rows := []domain.Transaction{correction, loose, splitIn("USD", -1, -2)}
	ledger := NewNettedLedger(rows)
	if ledger[0].CountsInReports() || ledger[1].HasSplits() || !ledger[2].HasSplits() {
		t.Errorf("got %+v", ledger)
	}
	if rows[0].ExcludeFromReports || !rows[1].HasSplits() {
		t.Error("the transactions themselves were changed")
	}
	if same := NewNettedLedger(rows[2:]); &same[0] != &rows[2] {
		t.Error("nothing had to change, but the transactions were copied")
	}
}
