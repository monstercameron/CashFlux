// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

func seedDirectionHouse(t *testing.T, now *time.Time) *Host {
	t.Helper()
	h, _, _ := openLoanApp(t, func() time.Time { return *now }, []domain.Account{
		{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(5000_00)},
		{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, Scope: domain.ScopeShared, OpeningBalance: usd(1000_00)},
	}, nil, nil)
	mustDo := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, c := range []domain.Category{
			{ID: "food", Name: "Food", Kind: domain.KindExpense},
			{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
			{ID: "trip", Name: "Trip", Kind: domain.KindExpense},
		} {
			if err := kernel.Put(tx, kernel.Categories, c); err != nil {
				return err
			}
		}
		for _, txRow := range []domain.Transaction{
			{ID: "oct-start", AccountID: "chk", CategoryID: "food", Date: utcOn(2026, 10, 5), Amount: usd(-1_00)},
			{ID: "nov-food", AccountID: "chk", CategoryID: "food", Date: utcOn(2026, 11, 5), Amount: usd(-100_00)},
			{ID: "nov-fun", AccountID: "chk", CategoryID: "fun", Date: utcOn(2026, 11, 5), Amount: usd(-100_00)},
			{ID: "nov-trip", AccountID: "chk", CategoryID: "trip", Date: utcOn(2026, 11, 5), Amount: usd(-100_00)},
		} {
			if err := kernel.Put(tx, kernel.Transactions, txRow); err != nil {
				return err
			}
		}
		return kernel.Put(tx, kernel.Goals, domain.Goal{ID: "g", Name: "Trip goal", AccountID: "sav", TargetAmount: usd(5000_00), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
	}}); err != nil {
		t.Fatal(err)
	}
	_, err := h.Budgets.SetPoolLeftover(t.Context(), false)
	mustDo(err)
	for _, id := range []string{"food", "fun", "trip"} {
		_, err = h.Budgets.Add(t.Context(), budgets.Draft{ID: id, Name: id, CategoryIDs: []string{id}, OwnerID: budgets.Shared, Period: budgets.Monthly, Amount: usd(300_00), Day: utcOn(2026, 11, 1)})
		mustDo(err)
	}
	return h
}

func editBudget(t *testing.T, h *Host, id string, day time.Time, fn func(*budgets.Draft)) {
	t.Helper()
	fm, err := h.Budgets.Form(t.Context(), id, day)
	if err != nil {
		t.Fatal(err)
	}
	fm.Draft.Day = day
	fn(&fm.Draft)
	if _, err := h.Budgets.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
		t.Fatal(err)
	}
}

func TestDirectionHistoryAgreesAcrossReaders(t *testing.T) {
	now := utcOn(2026, 12, 10).Add(12 * time.Hour)

	t.Run("saving in december keeps november spending everywhere and renaming in november keeps december saving", func(t *testing.T) {
		h := seedDirectionHouse(t, &now)
		if _, err := h.Budgets.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, BudgetIDs: []string{"food", "fun", "trip"}, GoalID: "g"}); err != nil {
			t.Fatal(err)
		}
		editBudget(t, h, "fun", utcOn(2026, 12, 10), func(d *budgets.Draft) { d.Saving = true })

		lo, err := h.Budgets.Leftover(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		if lo.Found != usd(600_00) {
			t.Errorf("November leftover Found = %v, want $600.00", lo.Found)
		}
		for _, b := range lo.Budgets {
			if b.ID == "fun" && b.Excluded != "" {
				t.Errorf("November leftover excluded fun as %q, want empty", b.Excluded)
			}
		}
		novFacts, err := h.Assistant.Answer(t.Context(), "how were my budgets in november")
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range novFacts {
			if f.Name == "fun" && f.Kind != assistant.SayBudgetWas {
				t.Errorf("Assistant November fun = %s (%v), want SayBudgetWas ($200)", f.Kind, f.Amount)
			}
		}

		// Rename only while viewing November: December direction must stay saving.
		editBudget(t, h, "fun", utcOn(2026, 11, 1), func(d *budgets.Draft) { d.Name = "Fun!" })
		hp, err := h.Dashboard.Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileBudgets: {}}})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range hp.Tiles.Budgets.Rows {
			if r.ID == "fun" && !r.Saving {
				t.Errorf("Home after renaming in Nov: fun.Saving = false, want true")
			}
		}
		decFacts, err := h.Assistant.Answer(t.Context(), "how are my budgets doing")
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range decFacts {
			if f.Name == "Fun!" && f.Kind != assistant.SayBudgetShort {
				t.Errorf("Assistant December Fun! after renaming in Nov = %s, want SayBudgetShort", f.Kind)
			}
		}
	})

	t.Run("saving from january keeps december spending on Home and Assistant", func(t *testing.T) {
		h := seedDirectionHouse(t, &now)
		editBudget(t, h, "fun", utcOn(2027, 1, 1), func(d *budgets.Draft) { d.Saving = true })
		hp, err := h.Dashboard.Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileBudgets: {}}})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range hp.Tiles.Budgets.Rows {
			if r.ID == "fun" && r.Saving {
				t.Errorf("Home in Dec when fun saves from Jan: fun.Saving = true, want false")
			}
		}
		decFacts, err := h.Assistant.Answer(t.Context(), "how are my budgets doing")
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range decFacts {
			if f.Name == "fun" && f.Kind != assistant.SayBudget {
				t.Errorf("Assistant in Dec when fun saves from Jan = %s, want SayBudget", f.Kind)
			}
		}
	})
}
