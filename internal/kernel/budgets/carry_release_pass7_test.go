// SPDX-License-Identifier: MIT

package budgets_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

func pass7All(p budgets.Page) int64 {
	total := p.Unassigned.Amount + p.Planned.Amount.Amount + p.Saved.Amount.Amount
	for _, l := range p.Budgets {
		total += l.CarriedIn.Amount + l.Raised.Amount
	}
	return total
}

// TestCarryReleasePass7_MultiMonthAndStraddleRestartCarry verifies Budgets pass-7 F2:
// RestartCarry and same-period edits (cap, cap-revert, stop, remove, stop-then-resume) preserve
// EffectiveMonth across Quarterly, Yearly, and straddling Weekly/Biweekly periods so finished
// months keep their prior carry while no saving carry leaks into the restarted month.
func TestCarryReleasePass7_MultiMonthAndStraddleRestartCarry(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	type pastCheck struct {
		label string
		view  budgets.View
		want  int64
	}
	specs := []struct {
		name      string
		period    budgets.Period
		start     time.Time
		switchDay time.Time
		secondDay time.Time
		resumeDay time.Time
		pastViews []pastCheck
		laterDay  time.Time
		laterView budgets.View
	}{
		{
			name: "Quarterly", period: budgets.Quarterly,
			start: day(2026, 7, 1), switchDay: day(2026, 12, 2), secondDay: day(2026, 12, 10), resumeDay: day(2026, 12, 15),
			pastViews: []pastCheck{
				{"Oct", budgets.View{From: day(2026, 10, 1), To: day(2026, 10, 31)}, 300_00},
				{"Nov", budgets.View{From: day(2026, 11, 1), To: day(2026, 11, 30)}, 300_00},
			},
			laterDay: day(2027, 1, 10), laterView: budgets.View{From: day(2027, 1, 1), To: day(2027, 1, 31)},
		},
		{
			name: "Yearly", period: budgets.Yearly,
			start: day(2025, 1, 1), switchDay: day(2026, 12, 2), secondDay: day(2026, 12, 10), resumeDay: day(2026, 12, 15),
			pastViews: []pastCheck{
				{"Nov2026", budgets.View{From: day(2026, 11, 1), To: day(2026, 11, 30)}, 300_00},
			},
			laterDay: day(2027, 1, 10), laterView: budgets.View{From: day(2027, 1, 1), To: day(2027, 1, 31)},
		},
		{
			name: "Weekly", period: budgets.Weekly,
			start: day(2026, 10, 4), switchDay: day(2026, 12, 2), secondDay: day(2026, 12, 3), resumeDay: day(2026, 12, 4),
			pastViews: []pastCheck{
				{"Nov30Straddle", budgets.View{From: day(2026, 11, 29), To: day(2026, 11, 30)}, 2400_00},
			},
			laterDay: day(2026, 12, 15), laterView: budgets.View{From: day(2026, 12, 1), To: day(2026, 12, 31)},
		},
		{
			name: "Biweekly", period: budgets.EveryTwoWeeks,
			start: day(2026, 10, 4), switchDay: day(2026, 12, 2), secondDay: day(2026, 12, 5), resumeDay: day(2026, 12, 8),
			pastViews: []pastCheck{
				{"Nov30Straddle", budgets.View{From: day(2026, 11, 29), To: day(2026, 11, 30)}, 1200_00},
			},
			laterDay: day(2026, 12, 20), laterView: budgets.View{From: day(2026, 12, 1), To: day(2026, 12, 31)},
		},
	}

	decView := budgets.View{From: day(2026, 12, 1), To: day(2026, 12, 31)}
	actions := []string{"just-switch", "stop", "cap", "cap-revert", "remove", "stop-then-resume"}

	for _, sp := range specs {
		for _, act := range actions {
			t.Run(sp.name+"/"+act, func(t *testing.T) {
				f, api := seedPass5House(t, sp.switchDay.Add(12*time.Hour), budgets.ZeroBased)
				ctx := t.Context()
				if _, err := api.Add(ctx, budgets.Draft{
					ID: "em", Name: "Emergency", CategoryIDs: []string{"save"}, OwnerID: budgets.Shared,
					Period: sp.period, Amount: usd(300_00), Day: sp.start, CarryOver: true, Saving: true,
				}); err != nil {
					t.Fatal(err)
				}
				for _, pv := range sp.pastViews {
					if got := lineByID(t, page(t, api, pv.view), "em").CarriedIn.Amount; got != pv.want {
						t.Fatalf("before switch %s: em.CarriedIn = %d, want %d", pv.label, got, pv.want)
					}
				}

				fm, err := api.Form(ctx, "em", sp.switchDay.Add(12*time.Hour))
				if err != nil {
					t.Fatal(err)
				}
				fm.Draft.Saving = false
				if _, err := api.Edit(ctx, budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
					t.Fatal(err)
				}

				f.Clock.Set(sp.secondDay.Add(12 * time.Hour))
				beforeAct := f.Store.Dump()
				var rec kernel.Receipt
				if act != "just-switch" {
					fm, err = api.Form(ctx, "em", sp.secondDay.Add(12*time.Hour))
					if err != nil {
						t.Fatal(err)
					}
					switch act {
					case "stop", "stop-then-resume":
						fm.Draft.CarryOver = false
						rec, err = api.Edit(ctx, budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
					case "cap":
						fm.Draft.CarryPeriods = 2
						rec, err = api.Edit(ctx, budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
					case "cap-revert":
						fm.Draft.CarryPeriods = 2
						if _, err = api.Edit(ctx, budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
							t.Fatal(err)
						}
						fm, err = api.Form(ctx, "em", sp.secondDay.Add(12*time.Hour))
						if err != nil {
							t.Fatal(err)
						}
						beforeAct = f.Store.Dump()
						fm.Draft.CarryPeriods = 0
						rec, err = api.Edit(ctx, budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
					case "remove":
						rec, err = api.Remove(ctx, "em", fm.Stamp)
					}
					if err != nil {
						t.Fatal(err)
					}
					if act == "stop-then-resume" {
						f.Clock.Set(sp.resumeDay.Add(12 * time.Hour))
						fm, err = api.Form(ctx, "em", sp.resumeDay.Add(12*time.Hour))
						if err != nil {
							t.Fatal(err)
						}
						beforeAct = f.Store.Dump()
						fm.Draft.CarryOver = true
						rec, err = api.Edit(ctx, budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp})
						if err != nil {
							t.Fatal(err)
						}
					}
				}
				afterAct := f.Store.Dump()

				for _, pv := range sp.pastViews {
					if got := lineByID(t, page(t, api, pv.view), "em").CarriedIn.Amount; got != pv.want {
						t.Errorf("past %s after %s: em.CarriedIn = %d, want %d", pv.label, act, got, pv.want)
					}
				}
				decPg := page(t, api, decView)
				if !decPg.CarriedIn.Amount.IsZero() {
					t.Errorf("Dec Page.CarriedIn = %v, want $0.00", decPg.CarriedIn.Amount)
				}
				if act != "remove" {
					if got := lineByID(t, decPg, "em").CarriedIn; !got.IsZero() {
						t.Errorf("Dec em.CarriedIn = %v, want $0.00", got)
					}
				}

				if act != "just-switch" {
					undone, err := f.Undo(ctx, rec)
					if err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(beforeAct, f.Store.Dump()) {
						t.Errorf("%s: Undo did not restore exact store dump", act)
					}
					if _, err := f.Undo(ctx, undone); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(afterAct, f.Store.Dump()) {
						t.Errorf("%s: Redo did not restore exact store dump", act)
					}
				}

				if act != "stop" && act != "remove" {
					f.Clock.Set(sp.laterDay.Add(12 * time.Hour))
					beforeAll := pass7All(page(t, api, sp.laterView))
					fm, err = api.Form(ctx, "em", sp.laterDay.Add(12*time.Hour))
					if err != nil {
						t.Fatal(err)
					}
					fm.Draft.CarryOver = false
					if _, err := api.Edit(ctx, budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
						t.Fatal(err)
					}
					if afterAll := pass7All(page(t, api, sp.laterView)); afterAll != beforeAll {
						t.Errorf("later stop ALL mismatch: before=%d after=%d", beforeAll, afterAll)
					}
				}
			})
		}
	}

	t.Run("Quarterly spend->save->spend mid-quarter releases zero", func(t *testing.T) {
		oct10 := day(2026, 10, 10).Add(12 * time.Hour)
		nov10 := day(2026, 11, 10).Add(12 * time.Hour)
		dec2 := day(2026, 12, 2).Add(12 * time.Hour)

		f, api := seedPass5House(t, oct10, budgets.ZeroBased)
		ctx := t.Context()
		if _, err := api.Add(ctx, budgets.Draft{
			ID: "em", Name: "Emergency", CategoryIDs: []string{"save"}, OwnerID: budgets.Shared,
			Period: budgets.Quarterly, Amount: usd(300_00), Day: day(2026, 7, 1), CarryOver: true, Saving: false,
		}); err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(nov10)
		fm, err := api.Form(ctx, "em", nov10)
		if err != nil {
			t.Fatal(err)
		}
		fm.Draft.Saving = true
		if _, err := api.Edit(ctx, budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
			t.Fatal(err)
		}
		f.Clock.Set(dec2)
		fm, err = api.Form(ctx, "em", dec2)
		if err != nil {
			t.Fatal(err)
		}
		fm.Draft.Saving = false
		if _, err := api.Edit(ctx, budgets.Edit{Draft: fm.Draft, Stamp: fm.Stamp}); err != nil {
			t.Fatal(err)
		}
		decPg := page(t, api, decView)
		if !decPg.CarriedIn.Amount.IsZero() {
			t.Errorf("Dec Page.CarriedIn = %v, want $0.00", decPg.CarriedIn.Amount)
		}
	})
}
