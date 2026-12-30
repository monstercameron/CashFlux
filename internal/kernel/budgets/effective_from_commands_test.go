// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMidPeriodStartCommandsPreviewSaveAndUndo(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.March, 18, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Type: domain.TypeChecking, Currency: "USD",
		OpeningBalance: usd(500000), BalanceAsOf: date(time.January, 1),
	})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "save", Name: "Save", Kind: domain.KindExpense},
	)
	mar15 := date(time.March, 15)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{
			ID: "food", Name: "Food", CategoryID: "food", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Limit: usd(50000), EffectiveFrom: mar15,
			LimitHistory: map[string]int64{"2026-03-15": 50000},
		},
		domain.Budget{
			ID: "save", Name: "Save", CategoryID: "save", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: usd(31000), EffectiveFrom: mar15,
			LimitHistory: map[string]int64{"2026-03-15": 31000},
		},
	)
	marView := budgets.View{From: date(time.March, 1), To: date(time.March, 31)}

	// Form reads standing limit $500, not $0 or prorated $274.19.
	fm := form(t, api, "food", date(time.March, 18))
	if fm.Amount != usd(50000) {
		t.Fatalf("Form Amount=%v, want $500.00", fm.Amount)
	}

	// AdjustPreview/AdjustAll this-period (-20%) scales prorated $274.19 -> $219.35 and saves identically.
	prev, err := api.AdjustPreview(t.Context(), budgets.Adjustment{Hundredths: -2000, Day: date(time.March, 18)})
	if err != nil {
		t.Fatal(err)
	}
	res, err := api.AdjustAll(t.Context(), budgets.Adjustment{Hundredths: -2000, Day: date(time.March, 18), Stamps: prev.Stamps})
	if err != nil {
		t.Fatal(err)
	}
	after := page(t, api, marView)
	for _, ch := range prev.Changes {
		if got := line(t, after, ch.ID).Limit; got != ch.After {
			t.Fatalf("this-period adjust %s: page Limit=%v, preview After=%v", ch.ID, got, ch.After)
		}
	}
	if _, err := f.Undo(t.Context(), res.Receipt); err != nil {
		t.Fatal(err)
	}

	// Raise for-good adds to standing $500 -> $550, and Raise this-period adds on top of prorated limit.
	fm = form(t, api, "food", date(time.March, 18))
	rec, err := api.Raise(t.Context(), budgets.Raise{ID: "food", Stamp: fm.Stamp, Amount: usd(5000), ForGood: true, Day: date(time.March, 18)})
	if err != nil {
		t.Fatal(err)
	}
	if got := form(t, api, "food", date(time.March, 18)).Amount; got != usd(55000) {
		t.Fatalf("after Raise ForGood: Form Amount=%v, want $550.00", got)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatal(err)
	}

	// Proposal editing the mid-month saving budget matches Page.Saved after SavePlan.
	prop, err := api.Proposal(t.Context(), budgets.PlanAsk{
		Day: date(time.March, 1), Start: budgets.StartNow,
		Kept: map[string]money.Money{"save": usd(62000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.SavePlan(t.Context(), prop.Plan); err != nil {
		t.Fatal(err)
	}
	pg := page(t, api, marView)
	gotTotal, err := pg.Planned.Amount.Add(pg.Saved.Amount)
	if err != nil || gotTotal != prop.Total.Amount {
		t.Fatalf("after SavePlan: Page Planned+Saved=%v, Proposal Total=%v", gotTotal, prop.Total.Amount)
	}
}
