// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestYearTableSortsByAmountAndPinsTotals pins budgets-1 use F4: sorting a month column in Year
// view orders rows numerically by amount (not alphabetically as text) and keeps All budgets and
// Expected by bills and goals pinned at the bottom.
func TestYearTableSortsByAmountAndPinsTotals(t *testing.T) {
	app, api := household(t)
	// Add a budget spending $90 in Jan (sorts after $310 lexicographically as "$90" > "$310",
	// and before $310 numerically).
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "hair", Name: "Haircuts", CategoryID: "hair", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(10000)})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hair-jan", Date: date(1, 10), CategoryID: "hair", AccountID: "checking", Amount: usd(-4500)})

	s := open(t, app, api, "/budgets?view=year&year=2026")
	s.WaitFor("year table", has(s, "Budgets in 2026", "All budgets", "Expected by bills and goals"))

	// Click Jan column header button to sort ascending by January amount:
	// Haircuts ($90), Food ($310), Rent ($1,200), then pinned All budgets ($1,600) and Expected.
	jan := s.QueryAll(`[role="columnheader"][data-period-key="2026-01"] button`)
	if len(jan) != 1 {
		t.Fatalf("expected 1 Jan column header button, got %d", len(jan))
	}
	jan[0].Click()
	s.Flush()

	var order []string
	for _, row := range s.QueryAll(`[role="rowgroup"] [role="row"]`) {
		key, _ := row.Attr("data-row-key")
		order = append(order, key)
	}
	want := []string{"hair", "food", "home", "row-total", "row-expected"}
	if !slices.Equal(order, want) {
		t.Errorf("row order after sorting by Jan = %v, want %v", order, want)
	}
	if pinned := len(s.QueryAll(`[role="rowgroup"] [data-rowhead="true"][data-total="true"]`)); pinned != 2 {
		t.Errorf("total-pinned row heads = %d, want 2 (All budgets and Expected)", pinned)
	}
}
