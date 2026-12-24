// SPDX-License-Identifier: MIT

package txntoolbar

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
)

func TestIssue554BudgetTagScopeCountsMatchingSplitLinesOnly(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	rows := []domain.Transaction{
		{
			ID: "split-untagged", Date: day, AccountID: "chk", Amount: money.New(-12_000, "USD"),
			Splits: []domain.CategorySplit{
				{CategoryID: "groceries", Amount: money.New(-8_000, "USD")},
				{CategoryID: "household", Amount: money.New(-4_000, "USD")},
			},
		},
		{
			ID: "dining-tagged", Date: day, AccountID: "chk", CategoryID: "dining",
			Tags: []string{"food"}, Amount: money.New(-3_000, "USD"),
		},
		{
			ID: "split-tagged", Date: day, AccountID: "chk", Tags: []string{"food"},
			Amount: money.New(-5_000, "USD"),
			Splits: []domain.CategorySplit{
				{CategoryID: "household", Amount: money.New(-2_000, "USD")},
				{CategoryID: "other", Amount: money.New(-3_000, "USD")},
			},
		},
	}
	f := txnfilter.Criteria{Category: "groceries", Tags: "food", ScopeAny: true}
	derived, err := Derive(rows, f, txnfilter.Labels{}, currency.Rates{Base: "USD"}, "USD", day)
	if err != nil {
		t.Fatal(err)
	}
	if derived.View.Spent != 16_000 {
		t.Fatalf("Spent = %d, want 16000 (got FullSpent=%d)", derived.View.Spent, derived.View.FullSpent)
	}
}

func TestIssue554LinkedRefundNetsOutOfSpentAndIncome(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	rows := []domain.Transaction{
		{ID: "jacket", Date: day, AccountID: "chk", CategoryID: "clothes", Amount: money.New(-20_000, "USD")},
		{ID: "refund", Date: day.AddDate(0, 0, 2), AccountID: "chk", CategoryID: "clothes", Amount: money.New(20_000, "USD")},
		{ID: "shoe", Date: day, AccountID: "chk", CategoryID: "clothes", Amount: money.New(-10_000, "USD")},
		{ID: "shoe-refund", Date: day.AddDate(0, 0, 3), AccountID: "chk", CategoryID: "clothes", Amount: money.New(3_000, "USD")},
	}
	links := []domain.TxnLink{
		{ID: "r1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"jacket", "refund"}},
		{ID: "r2", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"shoe", "shoe-refund"}},
	}
	derived, err := DeriveWithOptions(rows, DeriveOptions{
		Links: links, AllRows: rows, Rates: currency.Rates{Base: "USD"}, Base: "USD", Now: day,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Jacket netted to $0, shoe netted to $70 spent, neither refund is income.
	if derived.View.Spent != 7_000 || derived.View.Income != 0 || derived.View.Net != -7_000 {
		t.Fatalf("refund pair view = spent %d income %d net %d, want 7000/0/-7000", derived.View.Spent, derived.View.Income, derived.View.Net)
	}
	if len(derived.View.Categories) != 1 || derived.View.Categories[0].Minor != 7_000 {
		t.Fatalf("refund pair categories = %+v, want [{clothes 7000}]", derived.View.Categories)
	}
}

func TestIssue554SplitPartsAddUpToConvertedWhole(t *testing.T) {
	// €10.00 at 1.085 = $10.85. Split €3.33, €3.33, €3.34 must sum to $10.85, not $10.84.
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	rows := []domain.Transaction{
		{
			ID: "eur-split", Date: day, AccountID: "eur", Amount: money.New(-1_000, "EUR"),
			Splits: []domain.CategorySplit{
				{CategoryID: "a", Amount: money.New(-333, "EUR")},
				{CategoryID: "b", Amount: money.New(-333, "EUR")},
				{CategoryID: "c", Amount: money.New(-334, "EUR")},
			},
		},
	}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.085})}
	derived, err := Derive(rows, txnfilter.Criteria{}, txnfilter.Labels{}, rates, "USD", day)
	if err != nil {
		t.Fatal(err)
	}
	if derived.View.Spent != 1_085 {
		t.Fatalf("Spent = %d, want 1085", derived.View.Spent)
	}
	var sum int64
	for _, cat := range derived.View.Categories {
		sum += cat.Minor
	}
	if sum != derived.View.Spent {
		t.Fatalf("category split sum = %d, want %d (categories=%+v)", sum, derived.View.Spent, derived.View.Categories)
	}
}

func TestIssue641FilteredTransferIsNotUnpairedWhenPartnerExists(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	accounts := []domain.Account{
		{ID: "checking", Name: "Checking", Type: domain.AccountType("checking"), Currency: "USD"},
		{ID: "savings", Name: "Savings", Type: domain.AccountType("savings"), Currency: "USD"},
	}
	all := []domain.Transaction{
		{ID: "leg-out", Date: day, AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "g1", Amount: money.New(-50_000, "USD")},
		{ID: "leg-in", Date: day, AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "g1", Amount: money.New(50_000, "USD")},
		{ID: "orphan", Date: day, AccountID: "checking", TransferAccountID: "other", Amount: money.New(-1_000, "USD")},
	}
	derivedLinked, err := DeriveWithAccounts(all, accounts, txnfilter.Criteria{Account: "checking", From: "2026-12-01", To: "2026-12-31"}, txnfilter.Labels{}, currency.Rates{Base: "USD"}, "USD", day)
	if err != nil {
		t.Fatal(err)
	}
	if derivedLinked.View.UnpairedRows != 1 {
		t.Fatalf("UnpairedRows = %d, want 1 (only true orphan)", derivedLinked.View.UnpairedRows)
	}
	derivedOne, err := DeriveWithAccounts(all[:2], accounts, txnfilter.Criteria{Account: "checking"}, txnfilter.Labels{}, currency.Rates{Base: "USD"}, "USD", day)
	if err != nil {
		t.Fatal(err)
	}
	if derivedOne.View.UnpairedRows != 0 {
		t.Fatalf("linked transfer filtered to one account: UnpairedRows = %d, want 0", derivedOne.View.UnpairedRows)
	}
}
