// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/period"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

func TestZeroBasedIncompleteIncomeDoesNotShowFakeRolloverPoolOrSpread(t *testing.T) {
	v := budgetView{
		Base:               "USD",
		Method:             budgeting.MethodZeroBased,
		BannerIncome:       0,
		RolledOver:         50000,
		IncomeIncomplete:   true,
		IncomeMissingRates: []string{"EUR"},
	}
	f := render.New(t)
	f.Render(budgetIncomeAllocation(v, nil, false, true))
	node := byTestID(f, "div", "budgets-income-alloc")
	if node == nil || node.Attr("data-state") != "unavailable" {
		t.Fatalf("expected unavailable allocation state, got %+v", node)
	}
	msg := byTestID(f, "p", "budgets-alloc-income-missing")
	if msg == nil || !strings.Contains(msg.Text(), "EUR") {
		t.Fatalf("expected missing EUR income message, got %+v", msg)
	}
	if budgetSpreadReady(v) {
		t.Fatal("budgetSpreadReady must be false when income is incomplete")
	}
	pool := budgetSummaryPool(period.NewWindow(period.Month, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Sunday), v, false, 10000, true)
	if pool.fundHasPool || pool.zbbHero {
		t.Fatalf("zero-based pool must be unavailable when income is incomplete: %+v", pool)
	}
}

func TestBudgetMissingRateListCombinesIncomeAndIssues(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	_, chfErr := rates.Convert(money.New(100, "CHF"), "USD")
	_, eurErr := rates.Convert(money.New(100, "EUR"), "USD")
	got := budgetMissingRateList(
		budgetView{IncomeMissingRates: []string{"EUR"}},
		[]budgeting.ViewIssue{{Err: chfErr}, {Err: eurErr}},
	)
	if got != "EUR, CHF" {
		t.Fatalf("budgetMissingRateList = %q, want %q", got, "EUR, CHF")
	}
}
