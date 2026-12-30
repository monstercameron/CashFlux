// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

func lineByID(t *testing.T, p budgets.Page, id string) budgets.Line {
	t.Helper()
	for _, l := range p.Budgets {
		if l.ID == id {
			return l
		}
	}
	t.Fatalf("budget %q not found on page", id)
	return budgets.Line{}
}

// TestCarryReleasePass6_RestartCarrySamePeriodKeepsPastMonths verifies F2:
// switching a carrying saving budget to spending (RestartCarry) and then running StopCarry,
// CapCarry, Remove, or StopCarry -> StartCarry in the same period preserves finished past
// months/weeks while releasing $0 and leaking no saving carry into the restarted period.
func TestCarryReleasePass6_RestartCarrySamePeriodKeepsPastMonths(t *testing.T) {
	t.Run("monthly save->spend Dec 2 then second action Dec 10", func(t *testing.T) {
		for _, second := range []string{"stop", "cap", "remove", "stop-then-resume"} {
			t.Run(second, func(t *testing.T) {
				dec2 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
				dec10 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
				dec15 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

				f, api := seedPass5House(t, dec2, budgets.ZeroBased)
				if _, err := api.Add(t.Context(), budgets.Draft{
					ID: "em", Name: "Emergency", CategoryIDs: []string{"save"}, OwnerID: budgets.Shared,
					Period: budgets.Monthly, Amount: usd(300_00), Day: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
					CarryOver: true, Saving: true,
				}); err != nil {
					t.Fatal(err)
				}
				novV := carryMonthView(2026, 11, "")
				decV := carryMonthView(2026, 12, "")
				if got := lineByID(t, page(t, api, novV), "em").CarriedIn; got != usd(300_00) {
					t.Fatalf("Nov before switch: em.CarriedIn = %v, want $300.00", got)
				}

				fm, err := api.Form(t.Context(), "em", dec2)
				if err != nil {
					t.Fatal(err)
				}
				fm.Draft.Saving = false
				if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
					t.Fatal(err)
				}

				f.Clock.Set(dec10)
				fm, err = api.Form(t.Context(), "em", dec10)
				if err != nil {
					t.Fatal(err)
				}
				beforeSecond := f.Store.Dump()
				var rec kernel.Receipt
				switch second {
				case "stop", "stop-then-resume":
					fm.Draft.CarryOver = false
					rec, err = api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
				case "cap":
					fm.Draft.CarryPeriods = 2
					rec, err = api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
				case "remove":
					rec, err = api.Remove(t.Context(), "em", fm.Stamp)
				}
				if err != nil {
					t.Fatal(err)
				}
				if second == "stop-then-resume" {
					f.Clock.Set(dec15)
					fm, err = api.Form(t.Context(), "em", dec15)
					if err != nil {
						t.Fatal(err)
					}
					fm.Draft.CarryOver = true
					if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
						t.Fatal(err)
					}
				}

				novAfter := page(t, api, novV)
				if got := lineByID(t, novAfter, "em").CarriedIn; got != usd(300_00) {
					t.Errorf("Nov after %s: em.CarriedIn = %v, want $300.00", second, got)
				}
				decAfter := page(t, api, decV)
				if !decAfter.CarriedIn.Amount.IsZero() {
					t.Errorf("Dec after %s: Page.CarriedIn = %v, want $0.00", second, decAfter.CarriedIn.Amount)
				}
				if second != "remove" {
					if got := lineByID(t, decAfter, "em").CarriedIn; !got.IsZero() {
						t.Errorf("Dec after %s: em.CarriedIn = %v, want $0.00 (no saving carry leak)", second, got)
					}
				}

				if second != "stop-then-resume" {
					undone, err := f.Undo(t.Context(), rec)
					if err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(beforeSecond, f.Store.Dump()) {
						t.Errorf("%s: Undo did not restore exact bytes", second)
					}
					if _, err := f.Undo(t.Context(), undone); err != nil {
						t.Fatal(err)
					}
					if got := lineByID(t, page(t, api, novV), "em").CarriedIn; got != usd(300_00) {
						t.Errorf("Nov after Redo %s: em.CarriedIn = %v, want $300.00", second, got)
					}
				}
			})
		}
	})

	t.Run("weekly save->spend Dec 2 then StopCarry Dec 3 preserves Nov week 4", func(t *testing.T) {
		dec2 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		dec3 := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

		f, api := seedPass5House(t, dec2, budgets.ZeroBased)
		if _, err := api.Add(t.Context(), budgets.Draft{
			ID: "em", Name: "Emergency", CategoryIDs: []string{"save"}, OwnerID: budgets.Shared,
			Period: budgets.Weekly, Amount: usd(300_00), Day: time.Date(2026, 10, 4, 0, 0, 0, 0, time.UTC),
			CarryOver: true, Saving: true,
		}); err != nil {
			t.Fatal(err)
		}
		novWkV := budgets.View{
			From: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC),
			To:   time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC),
		}
		if got := lineByID(t, page(t, api, novWkV), "em").CarriedIn; got != usd(2100_00) {
			t.Fatalf("Nov wk4 before switch: em.CarriedIn = %v, want $2,100.00", got)
		}

		fm, err := api.Form(t.Context(), "em", dec2)
		if err != nil {
			t.Fatal(err)
		}
		fm.Draft.Saving = false
		if _, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
			t.Fatal(err)
		}

		f.Clock.Set(dec3)
		fm, err = api.Form(t.Context(), "em", dec3)
		if err != nil {
			t.Fatal(err)
		}
		beforeStop := f.Store.Dump()
		fm.Draft.CarryOver = false
		rec, err := api.Edit(t.Context(), budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
		if err != nil {
			t.Fatal(err)
		}

		if got := lineByID(t, page(t, api, novWkV), "em").CarriedIn; got != usd(2100_00) {
			t.Errorf("Nov wk4 after Dec 3 stop: em.CarriedIn = %v, want $2,100.00", got)
		}
		decV := carryMonthView(2026, 12, "")
		if got := page(t, api, decV).CarriedIn.Amount; !got.IsZero() {
			t.Errorf("Dec after Dec 3 stop: Page.CarriedIn = %v, want $0.00", got)
		}

		undone, err := f.Undo(t.Context(), rec)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(beforeStop, f.Store.Dump()) {
			t.Error("weekly StopCarry Undo did not restore exact bytes")
		}
		if _, err := f.Undo(t.Context(), undone); err != nil {
			t.Fatal(err)
		}
		if got := lineByID(t, page(t, api, novWkV), "em").CarriedIn; got != usd(2100_00) {
			t.Errorf("Nov wk4 after Redo: em.CarriedIn = %v, want $2,100.00", got)
		}
	})
}
