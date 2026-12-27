// SPDX-License-Identifier: MIT

package budgets_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
)

// Report R7-S8-2: "Half for needs, 30% for wants, 20% for saving" must treat starter
// essential categories (Housing, Utilities, Groceries, Transport, Insurance, Health)
// as Needs without changing their Flex CategoryClass ("One amount"). Users can toggle
// Need/Want right in the plan, save it, and undo it cleanly.
func TestStartSplitUsesStarterNeedsAndInPlanToggle(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))
	setupAPI := setup.New(f.Kernel, nil)
	sp, err := setupAPI.Page(t.Context(), setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setupAPI.AddCategories(t.Context(), sp.Starters); err != nil {
		t.Fatal(err)
	}

	// Verify starter categories carry Need without changing CategoryClass (Flex untouched).
	cats := kerneltest.All(t, f, kernel.Categories)
	byID := map[string]domain.Category{}
	for _, c := range cats {
		byID[c.ID] = c
	}
	for _, id := range []string{"starter-housing", "starter-utilities", "starter-groceries", "starter-transport", "starter-insurance", "starter-health"} {
		if byID[id].Need != domain.NeedNeed {
			t.Errorf("starter %s Need = %q, want need", id, byID[id].Need)
		}
		if byID[id].CategoryClass != "" {
			t.Errorf("starter %s CategoryClass = %q, want empty so Flex is unchanged", id, byID[id].CategoryClass)
		}
	}
	if byID["starter-eating-out"].Need != domain.NeedUnset {
		t.Errorf("starter-eating-out Need = %q, want unset", byID["starter-eating-out"].Need)
	}

	// Report numbers: income $2,400; Housing $900, Groceries $400, Eating out $150,
	// Transport $200, Utilities $150; Plan January 2027 with StartSplit.
	api := budgets.New(f.Kernel)
	if _, err := api.SetMethod(t.Context(), budgets.ZeroBased); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(240000)}); err != nil {
		t.Fatal(err)
	}
	jan := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-housing", Name: "Housing", CategoryID: "starter-housing", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(90000)},
		domain.Budget{ID: "b-groceries", Name: "Groceries", CategoryID: "starter-groceries", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(40000)},
		domain.Budget{ID: "b-eating", Name: "Eating out", CategoryID: "starter-eating-out", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(15000)},
		domain.Budget{ID: "b-transport", Name: "Transport", CategoryID: "starter-transport", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(20000)},
		domain.Budget{ID: "b-utilities", Name: "Utilities", CategoryID: "starter-utilities", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(15000)},
	)

	prop, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: jan, Start: budgets.StartSplit})
	if err != nil {
		t.Fatal(err)
	}
	rowOf := func(p budgets.Proposal, id string) budgets.ProposalRow {
		i := slices.IndexFunc(p.Rows, func(r budgets.ProposalRow) bool { return r.ID == id })
		if i < 0 {
			t.Fatalf("missing row %s", id)
		}
		return p.Rows[i]
	}

	// Housing, Groceries, Transport, Utilities share the 50% ($1,200) Needs target; Eating out gets 30% ($720) Wants.
	if got := rowOf(prop, "b-housing"); got.Part != budgets.Needs || got.Amount != usd(65455) {
		t.Errorf("Housing = (%s, %v), want (needs, $654.55) — must not fall to $360 in wants", got.Part, got.Amount)
	}
	if got := rowOf(prop, "b-groceries"); got.Part != budgets.Needs || got.Amount != usd(29091) {
		t.Errorf("Groceries = (%s, %v), want (needs, $290.91)", got.Part, got.Amount)
	}
	if got := rowOf(prop, "b-transport"); got.Part != budgets.Needs || got.Amount != usd(14545) {
		t.Errorf("Transport = (%s, %v), want (needs, $145.45)", got.Part, got.Amount)
	}
	if got := rowOf(prop, "b-utilities"); got.Part != budgets.Needs || got.Amount != usd(10909) {
		t.Errorf("Utilities = (%s, %v), want (needs, $109.09)", got.Part, got.Amount)
	}
	if got := rowOf(prop, "b-eating"); got.Part != budgets.Wants || got.Amount != usd(72000) {
		t.Errorf("Eating out = (%s, %v), want (wants, $720.00)", got.Part, got.Amount)
	}

	// Toggle Eating out to Needs and Transport to Wants right in the proposal, save, verify, and Undo.
	toggled, err := api.Proposal(t.Context(), budgets.PlanAsk{
		Day: jan, Start: budgets.StartSplit,
		Parts: map[string]budgets.PlanPart{"b-eating": budgets.Needs, "b-transport": budgets.Wants},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rowOf(toggled, "b-eating").Part != budgets.Needs || rowOf(toggled, "b-transport").Part != budgets.Wants {
		t.Fatalf("toggled parts = eating:%s transport:%s, want needs / wants", rowOf(toggled, "b-eating").Part, rowOf(toggled, "b-transport").Part)
	}
	rec, err := api.SavePlan(t.Context(), toggled.Plan)
	if err != nil {
		t.Fatal(err)
	}
	after := map[string]domain.Category{}
	for _, c := range kerneltest.All(t, f, kernel.Categories) {
		after[c.ID] = c
	}
	if after["starter-eating-out"].Need != domain.NeedNeed || after["starter-transport"].Need != domain.NeedWant {
		t.Errorf("saved Need marks = eating:%q transport:%q, want need / want", after["starter-eating-out"].Need, after["starter-transport"].Need)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}
	undone := map[string]domain.Category{}
	for _, c := range kerneltest.All(t, f, kernel.Categories) {
		undone[c.ID] = c
	}
	if undone["starter-eating-out"].Need != domain.NeedUnset || undone["starter-transport"].Need != domain.NeedNeed {
		t.Errorf("undone Need marks = eating:%q transport:%q, want unset / need", undone["starter-eating-out"].Need, undone["starter-transport"].Need)
	}
}
