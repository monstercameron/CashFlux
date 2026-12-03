// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"math"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
)

func TestBC6N8IncomeAllocationReportsOverflow(t *testing.T) {
	view := budgetView{BannerIncome: math.MaxInt64, RolledOver: 1}
	if _, err := resolveAllocationChecked(view); err == nil {
		t.Fatal("expected income-pool overflow")
	}
	if got := resolveAllocation(view); got.Pool != 0 || got.PlanPct != 0 {
		t.Fatalf("unchecked fallback leaked wrapped values: %+v", got)
	}
	f := render.New(t)
	f.Render(budgetIncomeAllocation(view, nil, false, false))
	if got := strings.Join(strings.Fields(f.Text()), " "); got != "We could not calculate this income split." {
		t.Fatalf("income allocation overflow message = %q", got)
	}
}

func TestBudgetSpendRailLabelsItsActualAxis(t *testing.T) {
	for _, tc := range []struct {
		name string
		view budgetView
		want string
	}{
		{
			name: "income larger than assignment",
			view: budgetView{Base: "USD", BannerIncome: 706300, TotalLimit: 365933, TotalSpent: 251250},
			want: "Spending fills 35% of the $7,063.00 scale",
		},
		{
			name: "assignment and savings larger than income",
			view: budgetView{Base: "USD", BannerIncome: 300000, TotalLimit: 340000, SavingsAssigned: 60000, TotalSpent: 120000},
			want: "Spending fills 30% of the $4,000.00 scale",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := render.New(t)
			f.Render(budgetIncomeAllocation(tc.view, nil, false, true))
			rail := byTestID(f, "div", "budgets-spend-rail")
			if rail == nil {
				t.Fatal("spend rail did not render")
			}
			if got := rail.Attr("aria-label"); got != tc.want {
				t.Errorf("spend rail accessible name = %q, want %q", got, tc.want)
			}
		})
	}
}
