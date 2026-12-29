// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEditReparentWarnsEndedBudget(t *testing.T) {
	ctx := t.Context()
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	sep := catTestDay(2026, 9, 1)
	nov := catTestDay(2026, 11, 3)
	novStart := catTestDay(2026, 11, 1)
	decStart := catTestDay(2026, 12, 1)
	seedInto(w, kernel.Categories,
		spendCat("food", "Food", ""),
		spendCat("shop", "Groceries", "food"),
		spendCat("other", "Other", ""),
	)
	seedInto(w, kernel.Transactions,
		catTx("a", nov, "shop", -300_00),
		catTx("o", nov, "other", -100_00),
	)
	seedInto(w, kernel.Budgets, domain.Budget{
		ID: "b", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly,
		Limit: catTestUSD(250_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		EffectiveFrom: sep, EndedOn: decStart,
	})

	// Moving shop out of ended budget's parent warns about Nov $300 -> $0.
	formOut, err := w.h.Categories.Form(ctx, "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	formOut.Draft.PartOfID = ""
	effOut, err := w.h.Categories.TryEdit(ctx, formOut.Draft)
	if err != nil {
		t.Fatal(err)
	}
	if len(effOut.Earlier) != 1 || effOut.Earlier[0].Name != "Food" || !effOut.Earlier[0].Month.Equal(novStart) ||
		effOut.Earlier[0].Before != money.New(300_00, "USD") || effOut.Earlier[0].After != money.New(0, "USD") {
		t.Fatalf("move out earlier = %+v, want Food %v 300 -> 0", effOut.Earlier, novStart)
	}

	// Moving other into ended budget's parent warns about Nov $300 -> $400.
	formIn, err := w.h.Categories.Form(ctx, "other", "")
	if err != nil {
		t.Fatal(err)
	}
	formIn.Draft.PartOfID = "food"
	effIn, err := w.h.Categories.TryEdit(ctx, formIn.Draft)
	if err != nil {
		t.Fatal(err)
	}
	if len(effIn.Earlier) != 1 || effIn.Earlier[0].Name != "Food" || !effIn.Earlier[0].Month.Equal(novStart) ||
		effIn.Earlier[0].Before != money.New(300_00, "USD") || effIn.Earlier[0].After != money.New(400_00, "USD") {
		t.Fatalf("move in earlier = %+v, want Food %v 300 -> 400", effIn.Earlier, novStart)
	}
}

func TestMergeCategoryWithRemovedSpreadBillWarnsTargetPastMonths(t *testing.T) {
	ctx := t.Context()
	w := newCatMergeWorld(t, catTestDay(2026, 12, 20))
	sep := catTestDay(2026, 9, 1)
	nov := catTestDay(2026, 11, 3)
	novStart := catTestDay(2026, 11, 1)
	seedInto(w, kernel.Categories,
		spendCat("car", "Car", ""),
		spendCat("ins", "Insurance", ""),
	)
	seedInto(w, kernel.Transactions,
		catTx("a", nov, "car", -80_00),
	)
	seedInto(w, kernel.Budgets, domain.Budget{
		ID: "b", Name: "Car", CategoryID: "car", Period: domain.PeriodMonthly,
		Limit: catTestUSD(200_00), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		EffectiveFrom: sep,
	})
	seedInto(w, kernel.Recurring, domain.Recurring{
		ID: "y", Label: "Annual Insurance", AccountID: "chk", CategoryID: "ins",
		Amount: catTestUSD(-1200_00), Cadence: domain.CadenceYearly,
		NextDue:           time.Date(2027, time.September, 1, 0, 0, 0, 0, time.UTC),
		SmoothIntoBudgets: true,
		CreatedAt:         sep,
	})

	if _, err := w.h.Recurring.Remove(ctx, "y"); err != nil {
		t.Fatal(err)
	}

	details, err := w.h.Categories.Category(ctx, "ins")
	if err != nil {
		t.Fatal(err)
	}
	ask := categories.Merge{FromID: "ins", Stamp: details.Stamp, Into: categories.MergeTarget{ID: "car"}}
	eff, err := w.h.Categories.TryMerge(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}
	if eff.Nothing {
		t.Fatalf("TryMerge.Nothing = true, want false when removed spread bill changes Car past months")
	}
	if len(eff.Earlier) != 1 || eff.Earlier[0].Name != "Car" || !eff.Earlier[0].Month.Equal(novStart) ||
		eff.Earlier[0].Before != money.New(80_00, "USD") || eff.Earlier[0].After.Amount <= eff.Earlier[0].Before.Amount {
		t.Fatalf("TryMerge.Earlier = %+v, want Car %v warning above $80", eff.Earlier, novStart)
	}

	merged, err := w.h.Categories.Merge(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}

	line := w.budgetLine("b", novStart)
	if line == nil || line.Gone() != eff.Earlier[0].After {
		t.Fatalf("car Nov spent after merge = %+v, want %v (matching TryMerge.Earlier)", line, eff.Earlier[0].After)
	}

	// Verify Undo and Redo succeed cleanly and restore the pre-merge budget figure.
	undo, err := w.h.Kernel.Undo(ctx, merged.Receipt)
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if line := w.budgetLine("b", novStart); line == nil || line.Gone().Amount != 80_00 {
		t.Fatalf("car Nov spent after Undo = %+v, want 8000", line)
	}
	if _, err := w.h.Kernel.Undo(ctx, undo); err != nil {
		t.Fatalf("Redo: %v", err)
	}
}
