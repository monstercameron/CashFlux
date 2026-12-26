// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

type failingOfferAPI struct {
	budgets.API
	offer budgets.CoverOffer
	err   error
}

func (f failingOfferAPI) CoverOffer(context.Context, budgets.CoverAsk) (budgets.CoverOffer, error) {
	return f.offer, f.err
}

func TestMoverSaysClearsStaleOfferOnError(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "en")

	stale := budgets.CoverOffer{
		Total: kernel.Total{Amount: money.New(45208, "USD")},
		Short: kernel.Total{Amount: money.Zero("USD")},
		Moves: []budgets.Move{{ToID: "food", FromNext: money.New(45208, "USD")}},
	}
	v := &mover{
		plan:      &plan{area: failingOfferAPI{err: errors.New("cannot borrow from next")}},
		asked:     asked{panel: panel{verb: coverVerb, id: everyID}},
		shown:     stale,
		of:        move{Source: fromOthers},
		live:      rx.NewEqual(stale, func(a, b budgets.CoverOffer) bool { return reflect.DeepEqual(a, b) }),
		liveDraft: rx.NewEqual(move{Source: fromOthers}, func(a, b move) bool { return reflect.DeepEqual(a, b) }),
	}

	if _, err := v.says(ctx, move{Source: fromNext}); err == nil {
		t.Fatal("expected error from CoverOffer")
	}
	if got := v.live.Peek(); got.Total.Amount.IsPositive() || len(got.Moves) != 0 {
		t.Fatalf("live offer was not cleared on error: %+v", got)
	}
	if label := v.buttonLabel(ctx, rx.Untracked()); strings.Contains(label, "452.08") {
		t.Fatalf("button label kept stale amount after error: %q", label)
	}
	if len(v.shown.Moves) != 0 {
		t.Fatalf("shown offer was not cleared on error: %+v", v.shown)
	}
}

func TestAttentionIDsAndAriaLabelsAreScoped(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithLocale(i18n.WithBundle(context.Background(), bundle), "en")

	p := &plan{}
	page := budgets.Page{
		CanEdit: true,
		Today:   time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC),
		From:    time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Budgets: []budgets.Line{{ID: "food", Name: "Food"}},
	}
	food, ok := p.need(ctx, budgets.Concern{Kind: budgets.IsOver, BudgetID: "food", Budget: "Food", Amount: money.New(5000, "USD")}, page)
	if !ok {
		t.Fatal("food concern hidden")
	}
	rent, ok := p.need(ctx, budgets.Concern{Kind: budgets.IsOver, BudgetID: "rent", Budget: "Rent", Amount: money.New(2000, "USD")}, page)
	if !ok {
		t.Fatal("rent concern hidden")
	}
	if food.Action.ID == rent.Action.ID {
		t.Errorf("duplicate attention action IDs: %q", food.Action.ID)
	}
	if got := food.ActionLabel.Resolve(ctx); got != "Move money to Food" {
		t.Errorf("food ActionLabel = %q, want %q", got, "Move money to Food")
	}
	if got := rent.ActionLabel.Resolve(ctx); got != "Move money to Rent" {
		t.Errorf("rent ActionLabel = %q, want %q", got, "Move money to Rent")
	}
	many, ok := p.need(ctx, budgets.Concern{Kind: budgets.SeveralOver, Count: 2, Amount: money.New(7000, "USD")}, page)
	if !ok {
		t.Fatal("several over concern hidden")
	}
	if got := many.Action.ID; strings.HasSuffix(got, "-") {
		t.Errorf("empty budgetID left trailing dash on action ID: %q", got)
	}
	if got := many.ActionLabel.Resolve(ctx); got != "Move money to overspent budgets" {
		t.Errorf("many ActionLabel = %q, want %q", got, "Move money to overspent budgets")
	}
	pace, ok := p.need(ctx, budgets.Concern{Kind: budgets.TooFastNow, BudgetID: "food", Budget: "Food", Amount: money.New(1000, "USD")}, page)
	if !ok {
		t.Fatal("pace concern hidden")
	}
	if got := pace.ActionLabel.Resolve(ctx); got != "See why for Food" {
		t.Errorf("pace ActionLabel = %q, want %q", got, "See why for Food")
	}
}
