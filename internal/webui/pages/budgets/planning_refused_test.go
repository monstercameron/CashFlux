// SPDX-License-Identifier: MIT

package budgets

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Part A M1: When a month plan amount is too large, the message must appear at
// the field (never as a load failure) and the stale "all your income" headline
// must not stand above the refused plan.
func TestRefusedMonthPlanShowsFieldErrorAndClearsSummary(t *testing.T) {
	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(706300, "USD")},
	)
	if _, err := api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: money.New(706300, "USD")}); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	first, err := api.Proposal(t.Context(), budgets.PlanAsk{Day: day, Start: budgets.StartNow})
	if err != nil {
		t.Fatal(err)
	}
	if first.Unassigned == nil || !first.Unassigned.IsZero() {
		t.Fatalf("initial Unassigned = %v, want $0", first.Unassigned)
	}

	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", copyCatalogForTest())
	ctx, owner := rx.NewRootContext(i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), "en"))
	defer owner.Dispose()
	ctx = design.Provide(ctx, &design.Runtime{
		Commits: rx.New(uint64(0)),
		Problem: func(err error) string {
			var invalid *kernel.InvalidError
			if errors.As(err, &invalid) && len(invalid.Problems) > 0 && invalid.Problems[0].Code == budgets.ProblemTooLarge {
				return "That amount is too large. Enter a smaller amount."
			}
			return err.Error()
		},
	})

	v := &planner{
		plan:  &plan{area: api},
		asked: asked{day: day},
		base:  "USD",
		typed: rx.NewEqual(map[string]*money.Money{}, func(a, b map[string]*money.Money) bool { return reflect.DeepEqual(a, b) }),
	}
	v.last.Store(&first)

	// 1. Oversized row amount: propose returns NO load error, clears comesTo, and attaches Bad note at the row.
	over := money.New(money.MaxMinor+1, "USD")
	v.typed.Set(map[string]*money.Money{"food": &over})
	got, loadErr := v.propose(ctx, &budgets.PlanAsk{Day: day, Start: budgets.StartNow, Kept: map[string]money.Money{"food": over}})
	if loadErr != nil {
		t.Fatalf("oversized row returned load error %v, want field problem without failed load", loadErr)
	}
	if len(got.problems) == 0 {
		t.Fatal("expected field problems on refused proposal")
	}
	if sentences := comesToProposed(ctx, got); len(sentences) != 0 {
		t.Errorf("comesToProposed above refused plan = %v, want empty", sentences)
	}
	rows := v.rows(ctx, rx.Untracked(), got)
	if len(rows) != 1 || rows[0].NoteTone != design.Bad || rows[0].Note != "That amount is too large. Enter a smaller amount." {
		t.Errorf("refused row = %+v, want Bad note with too-large message", rows)
	}

	// 2. Oversized Max field: checkDraft maps the kernel problem to field "max" so Worksheet puts it on the field.
	_, maxErr := v.checkDraft(ctx, planDraft{Start: string(budgets.StartNow), Max: &over})
	var invalid *kernel.InvalidError
	if !errors.As(maxErr, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Field != "max" || invalid.Problems[0].Code != budgets.ProblemTooLarge {
		t.Errorf("checkDraft oversized max = %v, want field=max code=%s", maxErr, budgets.ProblemTooLarge)
	}
	gotMax, loadErr := v.propose(ctx, &budgets.PlanAsk{Day: day, Start: budgets.StartNow, Max: &over})
	if loadErr != nil {
		t.Fatalf("oversized max returned load error %v, want field problem", loadErr)
	}
	if sentences := comesToProposed(ctx, gotMax); len(sentences) != 0 {
		t.Errorf("comesToProposed above refused max = %v, want empty", sentences)
	}
}

// An answer to an older question can come after the one to a newer question. What a refused amount leaves
// on the page is then still the newer one.
func TestALateAnswerIsNotWhatTheRefusedPlanShows(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(50000, "USD")},
	)
	ask := func(amount int64) *budgets.PlanAsk {
		return &budgets.PlanAsk{Day: f.Clock.Now(), Start: budgets.StartNow, Kept: map[string]money.Money{"food": money.New(amount, "USD")}}
	}
	older, newer, refused := ask(10000), ask(20000), ask(money.MaxMinor+1)
	v := &planner{plan: &plan{area: budgets.New(f.Kernel)}, ask: rx.New(older)}
	v.last.Store(&budgets.Proposal{})

	v.ask.Set(newer)
	for _, q := range []*budgets.PlanAsk{newer, older} {
		if _, err := v.propose(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	got, err := v.propose(t.Context(), refused)
	if err != nil || len(got.problems) == 0 {
		t.Fatalf("the amount is not refused: %v, %v", got.problems, err)
	}
	if len(got.Rows) != 1 || got.Rows[0].Amount != money.New(20000, "USD") {
		t.Errorf("the page shows %+v, want the plan with 200.00", got.Rows)
	}
}

func copyCatalogForTest() i18n.Catalog {
	return i18n.Catalog{Messages: map[string]string{
		"web.budgets.next.row":     "Spent {spent} in {month} · now {amount}",
		"web.budgets.next.current": "Now {amount}",
	}}
}
