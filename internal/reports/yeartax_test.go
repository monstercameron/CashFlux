// SPDX-License-Identifier: MIT

package reports

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestYearTaxRollupTotalsAndSort(t *testing.T) {
	start, end := dt(2025, time.January, 1), dt(2026, time.January, 1)
	txns := []domain.Transaction{
		incomeTxn("salary", 4000, dt(2025, time.January, 15)),
		incomeTxn("salary", 4000, dt(2025, time.July, 15)),
		incomeTxn("rental", 2000, dt(2025, time.March, 1)),
		expense("rental", 500, dt(2025, time.April, 1)),
		expense("food", 200, dt(2025, time.June, 12)),
		incomeTxn("salary", 9000, dt(2024, time.December, 31)),                                  // out of range — excluded
		{Amount: money.New(-1000, "USD"), TransferAccountID: "a", Date: dt(2025, time.June, 9)}, // transfer — excluded
	}

	got, err := YearTax(txns, 2025, start, end, usdRates())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Year != 2025 {
		t.Errorf("Year = %d, want 2025", got.Year)
	}
	if got.TotalIncome != 1000000 || got.TotalExpense != 70000 || got.NetIncome != 930000 {
		t.Errorf("totals = income %d expense %d net %d; want 1000000 / 70000 / 930000",
			got.TotalIncome, got.TotalExpense, got.NetIncome)
	}
	if len(got.Rows) != 3 {
		t.Fatalf("got %d rows, want 3 (salary, rental, food): %+v", len(got.Rows), got.Rows)
	}
	// Sorted by largest net magnitude: salary (800000) > rental (150000) > food (-20000).
	want := []YearTaxRow{
		{CategoryID: "salary", Income: 800000, Expense: 0, Net: 800000},
		{CategoryID: "rental", Income: 200000, Expense: 50000, Net: 150000},
		{CategoryID: "food", Income: 0, Expense: 20000, Net: -20000},
	}
	for i, w := range want {
		if got.Rows[i] != w {
			t.Errorf("row %d = %+v, want %+v", i, got.Rows[i], w)
		}
	}
}

func TestYearTaxEmpty(t *testing.T) {
	got, err := YearTax(nil, 2025, dt(2025, time.January, 1), dt(2026, time.January, 1), usdRates())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Rows) != 0 || got.TotalIncome != 0 || got.TotalExpense != 0 || got.NetIncome != 0 {
		t.Errorf("empty input should yield a zero summary, got %+v", got)
	}
	if got.Year != 2025 {
		t.Errorf("Year label should pass through even when empty, got %d", got.Year)
	}
}

func TestYearTaxMissingRateKeepsConvertibleTotalsAndNamesCurrency(t *testing.T) {
	start, end := dt(2025, time.January, 1), dt(2026, time.January, 1)
	txns := []domain.Transaction{
		incomeTxn("salary", 4000, dt(2025, time.January, 15)),
		expense("food", 200, dt(2025, time.June, 12)),
		{CategoryID: "travel", Amount: money.New(-15000, "JPY"), Date: dt(2025, time.July, 1)},
		{CategoryID: "bonus", Amount: money.New(50000, "EUR"), Date: dt(2025, time.August, 1)},
	}
	got, err := YearTax(txns, 2025, start, end, usdRates())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.TotalIncome != 400000 || got.TotalExpense != 20000 || got.NetIncome != 380000 {
		t.Fatalf("totals = %+v, want 400000 / 20000 / 380000", got)
	}
	if !slices.Equal(got.Missing, []string{"EUR", "JPY"}) {
		t.Fatalf("Missing = %v, want [EUR JPY]", got.Missing)
	}
	csvText := string(YearTaxCSV(got, func(id string) string { return id }, func(v int64) string { return money.FormatMinor(v, 2) }))
	if !strings.Contains(csvText, "EUR; JPY") || !strings.Contains(csvText, "4000.00") {
		t.Fatalf("CSV missing convertible totals or missing-rate row:\n%s", csvText)
	}
}

func TestYearTaxExcludesReportsFlagAndHandlesSplits(t *testing.T) {
	start, end := dt(2025, time.January, 1), dt(2026, time.January, 1)
	txns := []domain.Transaction{
		{
			CategoryID: "groceries", Date: dt(2025, time.March, 1), Amount: money.New(-10000, "USD"),
			Splits: []domain.CategorySplit{
				{CategoryID: "groceries", Amount: money.New(-12000, "USD")},
				{CategoryID: "groceries", Amount: money.New(2000, "USD")},
			},
		},
		{
			CategoryID: "groceries", Date: dt(2025, time.March, 2), Amount: money.New(-30000, "USD"),
			Splits: []domain.CategorySplit{
				{CategoryID: "groceries", Amount: money.New(-22000, "USD")},
				{CategoryID: "office", Amount: money.New(-8000, "USD")},
			},
		},
		{CategoryID: "groceries", Date: dt(2025, time.March, 3), Amount: money.New(-99900, "USD"), ExcludeFromReports: true},
	}
	got, err := YearTax(txns, 2025, start, end, usdRates())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.TotalExpense != 40000 || got.NetIncome != -40000 {
		t.Fatalf("totals = %+v, want TotalExpense=40000 NetIncome=-40000", got)
	}
	byCat := map[string]int64{}
	for _, r := range got.Rows {
		byCat[r.CategoryID] = r.Expense
	}
	if byCat["groceries"] != 32000 || byCat["office"] != 8000 {
		t.Fatalf("rows = %+v, want groceries=32000 office=8000", got.Rows)
	}
}
