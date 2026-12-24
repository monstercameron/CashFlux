// SPDX-License-Identifier: MIT

package txnview

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestSummarizeCountsExcludedRowsOnlyAsVisibleActivity(t *testing.T) {
	rows := []domain.Transaction{
		{ID: "spent", Amount: money.New(-10_000, "USD"), CategoryID: "rent"},
		{ID: "rebate", Amount: money.New(-3_000, "USD"), CategoryID: "rent", ExcludeFromReports: true},
		{ID: "income", Amount: money.New(4_000, "USD")},
	}
	view, err := Summarize(rows, currency.Rates{Base: "USD"}, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if view.Count != 3 || view.Excluded != 1 || view.Spent != 10_000 || view.Income != 4_000 || view.Net != -6_000 {
		t.Fatalf("summary = %+v", view)
	}
	if len(view.Categories) != 1 || view.Categories[0] != (CategoryTotal{ID: "rent", Minor: 10_000}) {
		t.Fatalf("categories = %+v", view.Categories)
	}
}

func TestSummarizeWithCategoriesKeepsFilteredCashflowAndBreakdownScopesDistinct(t *testing.T) {
	filtered := []domain.Transaction{{ID: "groceries", Amount: money.New(-20_000, "USD"), CategoryID: "food"}}
	categoryRows := []domain.Transaction{
		{ID: "groceries", Amount: money.New(-20_000, "USD"), CategoryID: "food"},
		{ID: "rent", Amount: money.New(-150_000, "USD"), CategoryID: "home"},
		{ID: "reimbursement", Amount: money.New(-30_000, "USD"), CategoryID: "home", ExcludeFromReports: true},
	}
	view, err := SummarizeWithCategories(filtered, categoryRows, currency.Rates{Base: "USD"}, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if view.Spent != 20_000 || len(view.Categories) != 2 || view.Categories[0] != (CategoryTotal{ID: "home", Minor: 150_000}) {
		t.Fatalf("view = %+v; filtered Spent should stay $200 while breakdown is $1,700", view)
	}
}

func TestSummarizeTransferPairAndUnpairedFactsOnce(t *testing.T) {
	rows := []domain.Transaction{
		{ID: "out", AccountID: "checking", TransferAccountID: "savings", TransferGroupID: "move", Amount: money.New(-5_000, "USD")},
		{ID: "in", AccountID: "savings", TransferAccountID: "checking", TransferGroupID: "move", Amount: money.New(5_000, "USD")},
		{ID: "orphan", AccountID: "checking", TransferAccountID: "savings", Amount: money.New(-700, "USD")},
	}
	view, err := Summarize(rows, currency.Rates{Base: "USD"}, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if view.Transferred != 5_700 || view.MovedRows != 2 || view.UnpairedRows != 1 {
		t.Fatalf("transfer summary = %+v", view)
	}
	if len(view.CountedTransfers) != len(rows) || !view.CountedTransfers[0] || view.CountedTransfers[1] || !view.CountedTransfers[2] {
		t.Fatalf("counted rows = %v", view.CountedTransfers)
	}
}

func TestSummarizePairsCrossCurrencyTransfersUsingRates(t *testing.T) {
	rows := []domain.Transaction{
		{ID: "out", AccountID: "checking", TransferAccountID: "savings", Amount: money.New(-12_500, "USD")},
		{ID: "in", AccountID: "savings", TransferAccountID: "checking", Amount: money.New(10_000, "EUR")},
	}
	view, err := Summarize(rows, currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if view.Transferred != 12_500 || view.UnpairedRows != 0 || view.MovedRows != 1 {
		t.Fatalf("cross-currency transfer summary = %+v", view)
	}
}

func TestSummarizeReportsMissingFXWithoutAddingUnconvertedRows(t *testing.T) {
	rows := []domain.Transaction{{ID: "eur", Amount: money.New(-1_200, "EUR")}, {ID: "usd", Amount: money.New(-500, "USD")}}
	view, err := Summarize(rows, currency.Rates{Base: "USD"}, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if view.Spent != 500 || view.Unconverted != 1 || view.UnconvertedByCurrency["EUR"] != 1 {
		t.Fatalf("summary = %+v", view)
	}
}

func TestSummarizeUsesSplitCategoriesAndChecksOverflow(t *testing.T) {
	rows := []domain.Transaction{{ID: "receipt", Amount: money.New(-5_000, "USD"), Splits: []domain.CategorySplit{
		{CategoryID: "food", Amount: money.New(-3_000, "USD")},
		{CategoryID: "home", Amount: money.New(-2_000, "USD")},
	}}}
	view, err := Summarize(rows, currency.Rates{Base: "USD"}, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Categories) != 2 || view.Categories[0] != (CategoryTotal{ID: "food", Minor: 3_000}) {
		t.Fatalf("split categories = %+v", view.Categories)
	}
	_, err = Summarize([]domain.Transaction{
		{ID: "a", Amount: money.New(math.MinInt64, "USD")},
		{ID: "b", Amount: money.New(-1, "USD")},
	}, currency.Rates{Base: "USD"}, "USD")
	if err == nil {
		t.Fatal("overflowing spent sum succeeded")
	}
}

func TestSummarizeNetsMixedSignSplitLinesPerCategory(t *testing.T) {
	rows := []domain.Transaction{{ID: "receipt", Amount: money.New(-10_000, "USD"), Splits: []domain.CategorySplit{
		{CategoryID: "food", Amount: money.New(-15_000, "USD")},
		{CategoryID: "returns", Amount: money.New(5_000, "USD")},
	}}}
	view, err := Summarize(rows, currency.Rates{Base: "USD"}, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if view.Spent != 10_000 || len(view.Categories) != 2 || view.Categories[0] != (CategoryTotal{ID: "food", Minor: 15_000}) || view.Categories[1] != (CategoryTotal{ID: "returns", Minor: -5_000}) {
		t.Fatalf("mixed-sign split summary = %+v", view)
	}
	if got := view.Categories[0].Minor + view.Categories[1].Minor; got != view.Spent {
		t.Fatalf("net category amount = %d, want spent %d", got, view.Spent)
	}
}

func TestCacheKeysRevisionAndFilterScope(t *testing.T) {
	cache := Cache{}
	rows := []domain.Transaction{{ID: "one", Amount: money.New(-100, "USD")}}
	rates := currency.Rates{Base: "USD"}
	first, err := cache.Get(1, "month", rows, rates, "USD")
	if err != nil {
		t.Fatal(err)
	}
	rows[0].Amount.Amount = -900
	second, err := cache.Get(1, "month", rows, rates, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if second.Spent != first.Spent {
		t.Fatal("same revision/scope did not reuse memoized result")
	}
	third, err := cache.Get(1, "month:category", rows, rates, "USD")
	if err != nil || third.Spent != 900 {
		t.Fatalf("new scope summary = %+v, %v", third, err)
	}
	fourth, err := cache.Get(2, "month:category", rows, rates, "USD")
	if err != nil || fourth.Spent != 900 {
		t.Fatalf("new revision summary = %+v, %v", fourth, err)
	}
	if _, ok := cache.Lookup(2, "month:category"); !ok {
		t.Fatal("cache lookup missed matching revision and scope")
	}
}

func TestSummarizeWithScopeAttributesCategoryAndMemberSplits(t *testing.T) {
	rows := []domain.Transaction{{
		ID:     "split-1",
		Amount: money.New(-10_000, "USD"),
		Splits: []domain.CategorySplit{
			{CategoryID: "dining", MemberID: "marcus", Amount: money.New(-3_333, "USD")},
			{CategoryID: "groceries", MemberID: "priya", Amount: money.New(-6_667, "USD")},
		},
	}}
	rates := currency.Rates{Base: "USD"}

	// Category-filtered view: headline Spent reflects Dining ($33.33), FullSpent retains $100.00.
	catView, err := SummarizeWithScope(rows, rows, nil, SplitScope{
		CategoryMatch: func(id string) bool { return id == "dining" },
	}, rates, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if catView.Spent != 3_333 || catView.FullSpent != 10_000 || catView.Net != -3_333 {
		t.Fatalf("category-scoped summary = %+v", catView)
	}

	// Member-filtered view: headline Spent AND category breakdown include only Marcus's $33.33 Dining line.
	memView, err := SummarizeWithScope(rows, rows, nil, SplitScope{
		MemberMatch: func(txn domain.Transaction, line domain.CategorySplit) bool {
			return txn.SplitLineHasOwner(line, "marcus")
		},
	}, rates, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if memView.Spent != 3_333 || memView.FullSpent != 10_000 {
		t.Fatalf("member-scoped summary = %+v", memView)
	}
	if len(memView.Categories) != 1 || memView.Categories[0] != (CategoryTotal{ID: "dining", Minor: 3_333}) {
		t.Fatalf("member-scoped categories = %+v", memView.Categories)
	}
}
