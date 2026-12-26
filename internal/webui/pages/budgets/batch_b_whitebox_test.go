// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

type stubOfferAPI struct {
	budgets.API
	offer budgets.CoverOffer
}

func (s stubOfferAPI) CoverOffer(context.Context, budgets.CoverAsk) (budgets.CoverOffer, error) {
	return s.offer, nil
}

func TestBudgetFormCategoryMatching(t *testing.T) {
	f := budgetForm{
		Choices: budgets.Choices{
			Categories: []budgets.CategoryChoice{
				{ID: "inc-bonus", Name: "Bonus", SavingOnly: true},
				{ID: "exp-pets-a", Name: "Pets", Parent: ""},
				{ID: "exp-pets-b", Name: "Pets", Parent: "Home"},
				{ID: "exp-food", Name: "Food"},
			},
		},
	}
	// Ineligible income category name must not resolve for a spending budget.
	if got := f.category(draft{Main: "Bonus"}); got != "" {
		t.Errorf("spending budget matched income category: %q", got)
	}
	// Income category name may resolve for a saving budget.
	if got := f.category(draft{Main: "Bonus", Draft: budgets.Draft{Saving: true}}); got != "inc-bonus" {
		t.Errorf("saving budget got %q, want inc-bonus", got)
	}
	// Ambiguous duplicate spending names must stay empty for kernel resolution.
	if got := f.category(draft{Main: "Pets"}); got != "" {
		t.Errorf("ambiguous name resolved to %q, want empty", got)
	}
	// Unique spending category name resolves cleanly.
	if got := f.category(draft{Main: "food"}); got != "exp-food" {
		t.Errorf("unique name got %q, want exp-food", got)
	}
	// Explicit ID always resolves.
	if got := f.category(draft{Main: "exp-pets-b"}); got != "exp-pets-b" {
		t.Errorf("explicit ID got %q, want exp-pets-b", got)
	}
}

func TestMoverSaysDoesNotClaimAllCoveredWhenMissingFX(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "en")
	amount := money.New(5000, "USD")
	offer := budgets.CoverOffer{
		Total: kernel.Total{Amount: amount, Missing: []string{"PLN"}},
		Short: kernel.Total{Amount: money.Zero("USD")},
	}
	v := &mover{
		plan:      &plan{area: stubOfferAPI{offer: offer}},
		asked:     asked{panel: panel{verb: coverVerb, id: "food"}},
		live:      rx.NewEqual(budgets.CoverOffer{}, func(a, b budgets.CoverOffer) bool { return reflect.DeepEqual(a, b) }),
		liveDraft: rx.NewEqual(move{}, func(a, b move) bool { return reflect.DeepEqual(a, b) }),
	}
	sentences, err := v.says(ctx, move{Source: fromOthers, Amount: &amount})
	if err != nil {
		t.Fatal(err)
	}
	var joined strings.Builder
	for _, s := range sentences {
		joined.WriteString(s.String(ctx))
	}
	got := joined.String()
	if strings.Contains(got, "All covered") {
		t.Errorf("mover.says claimed All covered despite missing FX: %q", got)
	}
	if !strings.Contains(got, "PLN") {
		t.Errorf("mover.says omitted missing FX currency PLN: %q", got)
	}
	if got := joinWords(ctx, []string{"EUR", "PLN"}); got != "EUR, PLN" {
		t.Errorf("joinWords = %q, want %q", got, "EUR, PLN")
	}
}

func TestTargetSwitchingAwayFromByDateClearsGoalID(t *testing.T) {
	f := budgetForm{}
	start := draft{
		Draft: budgets.Draft{
			Amount: money.Zero("USD"),
			Target: budgets.Target{Kind: budgets.ByDate, GoalID: "trip"},
		},
	}
	m := validate.NewTypedForm(context.Background(), start)
	fields := f.target(m)
	if len(fields) == 0 || fields[0].Binding.Set == nil {
		t.Fatal("target field missing Binding.Set")
	}
	fields[0].Binding.Set(string(budgets.RefillTo))
	if got := m.Peek().Target; got.Kind != budgets.RefillTo || got.GoalID != "" {
		t.Fatalf("after switching to RefillTo: target = %+v, want Kind=refill-up-to GoalID=\"\"", got)
	}
}
