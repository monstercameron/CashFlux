// SPDX-License-Identifier: MIT

package budgets_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestAllCommandsErrorViewerUndoAndEmptyHousehold verifies the Part 2 contract across all 25
// budgets commands: error rejection without partial writes, viewer denial (ErrForbidden), exact
// Undo restore, and clean behavior (no panic) on an empty household for every query and command.
func TestAllCommandsErrorViewerUndoAndEmptyHousehold(t *testing.T) {
	ctx := t.Context()

	t.Run("viewer denied on all 25 commands", func(t *testing.T) {
		f, api := household(t)
		seen := form(t, api, "dining-budget", time.Time{})
		f.Identity.Become(domain.RoleViewer)
		before := f.Store.Dump()

		calls := []struct {
			name string
			run  func() error
		}{
			{"Add", func() error { _, err := api.Add(ctx, draft("travel", 100)); return err }},
			{"Edit", func() error { _, err := api.Edit(ctx, budgets.Edit{Draft: seen.Draft, Stamp: seen.Stamp}); return err }},
			{"Remove", func() error { _, err := api.Remove(ctx, seen.ID, seen.Stamp); return err }},
			{"SavePlan", func() error {
				_, err := api.SavePlan(ctx, budgets.Plan{New: []budgets.Draft{draft("travel", 100)}})
				return err
			}},
			{"AdjustAll", func() error { _, err := api.AdjustAll(ctx, budgets.Adjustment{Hundredths: 100}); return err }},
			{"Raise", func() error {
				_, err := api.Raise(ctx, budgets.Raise{ID: seen.ID, Stamp: seen.Stamp, Amount: usd(100)})
				return err
			}},
			{"Release", func() error { _, err := api.Release(ctx, seen.ID, seen.Stamp, time.Time{}); return err }},
			{"CopyRaises", func() error { _, err := api.CopyRaises(ctx, time.Time{}, []string{seen.ID}); return err }},
			{"Cover", func() error { _, err := api.Cover(ctx, budgets.Cover{}); return err }},
			{"ApplyStandingCovers", func() error { _, err := api.ApplyStandingCovers(ctx); return err }},
			{"StopStandingCover", func() error { _, err := api.StopStandingCover(ctx, seen.ID); return err }},
			{"PauseTarget", func() error { _, err := api.PauseTarget(ctx, seen.ID, true); return err }},
			{"StartCarryOver", func() error { _, err := api.StartCarryOver(ctx, seen.ID, time.Time{}); return err }},
			{"SetLeftoverRule", func() error { _, err := api.SetLeftoverRule(ctx, budgets.LeftoverRule{}); return err }},
			{"MoveLeftover", func() error {
				_, err := api.MoveLeftover(ctx, budgets.MoveLeftover{Month: date(time.February, 1), Amount: usd(100)})
				return err
			}},
			{"SkipLeftover", func() error { _, err := api.SkipLeftover(ctx, "", date(time.February, 1)); return err }},
			{"SetIncome", func() error {
				_, err := api.SetIncome(ctx, budgets.Income{Kind: budgets.AllIncome, Months: 1})
				return err
			}},
			{"RemoveIncome", func() error { _, err := api.RemoveIncome(ctx); return err }},
			{"SetPoolLeftover", func() error { _, err := api.SetPoolLeftover(ctx, true); return err }},
			{"SetMethod", func() error { _, err := api.SetMethod(ctx, budgets.Flex); return err }},
			{"SetFlexAmount", func() error {
				_, err := api.SetFlexAmount(ctx, budgets.FlexAmount{Amount: usd(100), ForGood: true})
				return err
			}},
			{"Classify", func() error { _, err := api.Classify(ctx, nil); return err }},
			{"SetMonthlySavings", func() error { _, err := api.SetMonthlySavings(ctx, "checking", usd(100)); return err }},
			{"SpreadSavings", func() error { _, err := api.SpreadSavings(ctx, budgets.Spread{}); return err }},
			{"MatchGoal", func() error { _, err := api.MatchGoal(ctx, "g", usd(100)); return err }},
		}
		if len(calls) != 25 {
			t.Fatalf("tested %d commands, want 25", len(calls))
		}
		for _, c := range calls {
			if err := c.run(); !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("%s: got %v, want ErrForbidden", c.name, err)
			}
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("viewer calls mutated the store")
		}
	})

	t.Run("errors leave store unchanged on all 25 commands", func(t *testing.T) {
		checkErr := func(t *testing.T, name string, f *kerneltest.Fixture, wantErr error, run func() error) {
			t.Helper()
			before := f.Store.Dump()
			err := run()
			if err == nil {
				t.Fatalf("%s: expected error, got nil", name)
			}
			if wantErr != nil && !errors.Is(err, wantErr) {
				t.Fatalf("%s: got %v, want %v", name, err, wantErr)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("%s: failed command mutated the store", name)
			}
		}

		f, api := household(t)
		seen := form(t, api, "dining-budget", time.Time{})
		checkErr(t, "Add", f, kernel.ErrInvalid, func() error { _, err := api.Add(ctx, draft("travel", 0)); return err })
		checkErr(t, "Edit", f, kernel.ErrNotFound, func() error {
			bad := seen
			bad.ID = "gone"
			_, err := api.Edit(ctx, budgets.Edit{Draft: bad.Draft, Stamp: bad.Stamp})
			return err
		})
		checkErr(t, "Remove", f, kernel.ErrNotFound, func() error { _, err := api.Remove(ctx, "gone", "x"); return err })
		checkErr(t, "SavePlan", f, kernel.ErrConflict, func() error {
			_, err := api.SavePlan(ctx, budgets.Plan{Changes: []budgets.Change{{ID: seen.ID, Stamp: "old", Amount: usd(100)}}})
			return err
		})
		checkErr(t, "AdjustAll", f, kernel.ErrInvalid, func() error { _, err := api.AdjustAll(ctx, budgets.Adjustment{Hundredths: 0}); return err })
		checkErr(t, "Raise", f, kernel.ErrInvalid, func() error {
			_, err := api.Raise(ctx, budgets.Raise{ID: seen.ID, Stamp: seen.Stamp, Amount: usd(0)})
			return err
		})
		checkErr(t, "Release", f, kernel.ErrInvalid, func() error { _, err := api.Release(ctx, seen.ID, seen.Stamp, time.Time{}); return err })
		checkErr(t, "Cover", f, kernel.ErrInvalid, func() error {
			_, err := api.Cover(ctx, budgets.Cover{Moves: []budgets.Move{{ToID: seen.ID, Stamp: seen.Stamp}}})
			return err
		})
		checkErr(t, "StopStandingCover", f, kernel.ErrNotFound, func() error { _, err := api.StopStandingCover(ctx, "gone"); return err })
		checkErr(t, "PauseTarget", f, kernel.ErrNotFound, func() error { _, err := api.PauseTarget(ctx, "gone", true); return err })
		checkErr(t, "StartCarryOver", f, kernel.ErrNotFound, func() error { _, err := api.StartCarryOver(ctx, "gone", time.Time{}); return err })
		checkErr(t, "SetLeftoverRule", f, kernel.ErrInvalid, func() error {
			_, err := api.SetLeftoverRule(ctx, budgets.LeftoverRule{On: true, GoalID: "gone"})
			return err
		})
		checkErr(t, "MoveLeftover", f, kernel.ErrConflict, func() error {
			_, err := api.MoveLeftover(ctx, budgets.MoveLeftover{Month: date(time.February, 1), Amount: usd(100)})
			return err
		})
		checkErr(t, "SetIncome", f, kernel.ErrInvalid, func() error { _, err := api.SetIncome(ctx, budgets.Income{Kind: "bad"}); return err })
		checkErr(t, "SetMethod", f, kernel.ErrInvalid, func() error { _, err := api.SetMethod(ctx, "bad"); return err })
		checkErr(t, "SetFlexAmount", f, kernel.ErrInvalid, func() error {
			_, err := api.SetFlexAmount(ctx, budgets.FlexAmount{Amount: usd(-1), ForGood: true})
			return err
		})
		checkErr(t, "Classify", f, kernel.ErrNotFound, func() error {
			_, err := api.Classify(ctx, map[string]budgets.Class{"gone": budgets.Fixed})
			return err
		})
		checkErr(t, "SetMonthlySavings", f, kernel.ErrNotFound, func() error { _, err := api.SetMonthlySavings(ctx, "gone", usd(100)); return err })
		checkErr(t, "SpreadSavings", f, kernel.ErrInvalid, func() error {
			_, err := api.SpreadSavings(ctx, budgets.Spread{Amount: usd(100)})
			return err
		})
		checkErr(t, "MatchGoal", f, kernel.ErrNotFound, func() error { _, err := api.MatchGoal(ctx, "gone", usd(100)); return err })

		// Commands that accept empty/nil arguments without input errors still reject commit or unreadable-record failures cleanly.
		f.Store.FailCommits(errors.New("disk full"))
		checkErr(t, "SkipLeftover", f, nil, func() error { _, err := api.SkipLeftover(ctx, "", date(time.February, 1)); return err })
		f.Store.FailCommits(nil)

		fPrefs, apiPrefs := household(t)
		fPrefs.Unreadable("broken prefs stops commands")
		fPrefs.Store.Write(t, "settingskv", "cashflux:prefs", "{")
		checkErr(t, "CopyRaises", fPrefs, nil, func() error { _, err := apiPrefs.CopyRaises(ctx, time.Time{}, []string{"fun-budget"}); return err })
		checkErr(t, "RemoveIncome", fPrefs, nil, func() error { _, err := apiPrefs.RemoveIncome(ctx); return err })
		checkErr(t, "SetPoolLeftover", fPrefs, nil, func() error { _, err := apiPrefs.SetPoolLeftover(ctx, true); return err })

		fBroken, apiBroken := household(t)
		fBroken.Unreadable("broken budget stops standing covers")
		fBroken.Store.Write(t, "budgets", "broken", "{")
		checkErr(t, "ApplyStandingCovers", fBroken, nil, func() error { _, err := apiBroken.ApplyStandingCovers(ctx); return err })
	})

	t.Run("undo restores exact store on all 25 commands", func(t *testing.T) {
		checkUndo := func(t *testing.T, name string, f *kerneltest.Fixture, run func() (kernel.Receipt, error)) {
			t.Helper()
			before := f.Store.Dump()
			receipt, err := run()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !receipt.Changed() {
				t.Fatalf("%s: expected receipt.Changed() == true", name)
			}
			if _, err := f.Undo(ctx, receipt); err != nil {
				t.Fatalf("%s undo: %v", name, err)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("%s: undo did not restore exact store state", name)
			}
		}

		t.Run("Add", func(t *testing.T) {
			f, api := household(t)
			d := draft("", 5000)
			d.ID, d.Name, d.CategoryIDs, d.NewCategory = "pets-budget", "Pets", nil, "Pets"
			checkUndo(t, "Add", f, func() (kernel.Receipt, error) {
				got, err := api.Add(ctx, d)
				return got.Receipt, err
			})
		})

		t.Run("Edit", func(t *testing.T) {
			f, api := household(t)
			seen := form(t, api, "groceries-budget", time.Time{})
			seen.Amount, seen.Note = usd(45000), "updated"
			checkUndo(t, "Edit", f, func() (kernel.Receipt, error) {
				return api.Edit(ctx, budgets.Edit{Draft: seen.Draft, Stamp: seen.Stamp})
			})
		})

		t.Run("Remove", func(t *testing.T) {
			f, api := household(t)
			seen := form(t, api, "groceries-budget", time.Time{})
			checkUndo(t, "Remove", f, func() (kernel.Receipt, error) {
				return api.Remove(ctx, seen.ID, seen.Stamp)
			})
		})

		t.Run("SavePlan", func(t *testing.T) {
			f, api := household(t)
			seen := stamps(t, api)
			plan := budgets.Plan{
				Day:     date(time.April, 1),
				New:     []budgets.Draft{draft("travel", 7000)},
				Changes: []budgets.Change{{ID: "groceries-budget", Stamp: seen["groceries-budget"], Amount: usd(45000)}},
			}
			checkUndo(t, "SavePlan", f, func() (kernel.Receipt, error) { return api.SavePlan(ctx, plan) })
		})

		t.Run("AdjustAll", func(t *testing.T) {
			f, api := household(t)
			adj := budgets.Adjustment{Hundredths: 1000, Stamps: stamps(t, api)}
			checkUndo(t, "AdjustAll", f, func() (kernel.Receipt, error) {
				got, err := api.AdjustAll(ctx, adj)
				return got.Receipt, err
			})
		})

		t.Run("Raise", func(t *testing.T) {
			f, api := household(t)
			seen := form(t, api, "fun-budget", time.Time{})
			checkUndo(t, "Raise", f, func() (kernel.Receipt, error) {
				return api.Raise(ctx, budgets.Raise{ID: seen.ID, Stamp: seen.Stamp, Amount: usd(2500)})
			})
		})

		t.Run("Release", func(t *testing.T) {
			f, api := household(t)
			seen := form(t, api, "groceries-budget", time.Time{})
			checkUndo(t, "Release", f, func() (kernel.Receipt, error) {
				return api.Release(ctx, seen.ID, seen.Stamp, time.Time{})
			})
		})

		t.Run("CopyRaises", func(t *testing.T) {
			f, api := household(t)
			seen := form(t, api, "fun-budget", time.Time{})
			if _, err := api.Raise(ctx, budgets.Raise{ID: seen.ID, Stamp: seen.Stamp, Amount: usd(2500)}); err != nil {
				t.Fatal(err)
			}
			checkUndo(t, "CopyRaises", f, func() (kernel.Receipt, error) {
				return api.CopyRaises(ctx, time.Time{}, []string{"fun-budget"})
			})
		})

		t.Run("Cover", func(t *testing.T) {
			f, api := household(t)
			seen := form(t, api, "dining-budget", time.Time{})
			cover := budgets.Cover{Moves: []budgets.Move{{ToID: seen.ID, Stamp: seen.Stamp, From: map[string]money.Money{"fun-budget": usd(5000)}}}}
			checkUndo(t, "Cover", f, func() (kernel.Receipt, error) { return api.Cover(ctx, cover) })
		})

		t.Run("ApplyStandingCovers", func(t *testing.T) {
			f, api := coveredHousehold(t, domain.RecurringCover{AmountMinor: 5000})
			checkUndo(t, "ApplyStandingCovers", f, func() (kernel.Receipt, error) { return api.ApplyStandingCovers(ctx) })
		})

		t.Run("StopStandingCover", func(t *testing.T) {
			f, api := coveredHousehold(t, domain.RecurringCover{AmountMinor: 5000})
			checkUndo(t, "StopStandingCover", f, func() (kernel.Receipt, error) { return api.StopStandingCover(ctx, "dining-budget") })
		})

		t.Run("PauseTarget", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "PauseTarget", f, func() (kernel.Receipt, error) { return api.PauseTarget(ctx, "fun-budget", true) })
		})

		t.Run("StartCarryOver", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "StartCarryOver", f, func() (kernel.Receipt, error) {
				return api.StartCarryOver(ctx, "fun-budget", date(time.February, 14))
			})
		})

		t.Run("SetLeftoverRule", func(t *testing.T) {
			f, api := household(t)
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(50000), CurrentAmount: usd(0)})
			rule := budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: []string{"groceries-budget"}}
			checkUndo(t, "SetLeftoverRule", f, func() (kernel.Receipt, error) { return api.SetLeftoverRule(ctx, rule) })
		})

		t.Run("MoveLeftover", func(t *testing.T) {
			f, api := withLeftover(t, 100000)
			now := leftover(t, api, "")
			checkUndo(t, "MoveLeftover", f, func() (kernel.Receipt, error) {
				return api.MoveLeftover(ctx, budgets.MoveLeftover{Month: now.Month, Amount: now.Amount})
			})
		})

		t.Run("SkipLeftover", func(t *testing.T) {
			f, api := withLeftover(t, 100000)
			checkUndo(t, "SkipLeftover", f, func() (kernel.Receipt, error) {
				return api.SkipLeftover(ctx, "", date(time.February, 1))
			})
		})

		t.Run("SetIncome", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "SetIncome", f, func() (kernel.Receipt, error) {
				return api.SetIncome(ctx, budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(500000)})
			})
		})

		t.Run("RemoveIncome", func(t *testing.T) {
			f, api := household(t)
			if _, err := api.SetIncome(ctx, budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(500000)}); err != nil {
				t.Fatal(err)
			}
			checkUndo(t, "RemoveIncome", f, func() (kernel.Receipt, error) { return api.RemoveIncome(ctx) })
		})

		t.Run("SetPoolLeftover", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "SetPoolLeftover", f, func() (kernel.Receipt, error) { return api.SetPoolLeftover(ctx, true) })
		})

		t.Run("SetMethod", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "SetMethod", f, func() (kernel.Receipt, error) { return api.SetMethod(ctx, budgets.Flex) })
		})

		t.Run("SetFlexAmount", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "SetFlexAmount", f, func() (kernel.Receipt, error) {
				return api.SetFlexAmount(ctx, budgets.FlexAmount{Amount: usd(120000), ForGood: true})
			})
		})

		t.Run("Classify", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "Classify", f, func() (kernel.Receipt, error) {
				return api.Classify(ctx, map[string]budgets.Class{"dining": budgets.Fixed})
			})
		})

		t.Run("SetMonthlySavings", func(t *testing.T) {
			f, api := savers(t)
			checkUndo(t, "SetMonthlySavings", f, func() (kernel.Receipt, error) {
				return api.SetMonthlySavings(ctx, "b", usd(700))
			})
		})

		t.Run("SpreadSavings", func(t *testing.T) {
			f, api := savers(t)
			spread := budgets.Spread{Amount: usd(10000), Accounts: []budgets.MonthlySavings{{AccountID: "a", Amount: usd(1000)}, {AccountID: "b", Amount: usd(0)}}}
			checkUndo(t, "SpreadSavings", f, func() (kernel.Receipt, error) { return api.SpreadSavings(ctx, spread) })
		})

		t.Run("MatchGoal", func(t *testing.T) {
			f, api := savers(t)
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(50000), CurrentAmount: usd(0)})
			checkUndo(t, "MatchGoal", f, func() (kernel.Receipt, error) {
				return api.MatchGoal(ctx, "trip", usd(700))
			})
		})
	})

	t.Run("empty household queries and all 25 commands", func(t *testing.T) {
		f := kerneltest.New(t)
		api := budgets.New(f.Kernel)

		// All 14 queries behave cleanly on an empty household.
		if p, err := api.Page(ctx, budgets.View{}); err != nil || p.Opening.Case != budgets.NoBudgets || len(p.Budgets) != 0 {
			t.Errorf("Page: got %+v, %v", p.Opening, err)
		}
		if _, err := api.Why(ctx, "gone", time.Time{}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Why: got %v, want ErrNotFound", err)
		}
		if y, err := api.Year(ctx, 2026, ""); err != nil || len(y.Budgets) != 0 {
			t.Errorf("Year: got %d budgets, %v", len(y.Budgets), err)
		}
		if forms, err := api.Forms(ctx, time.Time{}); err != nil || len(forms) != 0 {
			t.Errorf("Forms: got %d, %v", len(forms), err)
		}
		if _, err := api.Form(ctx, "gone", time.Time{}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Form: got %v, want ErrNotFound", err)
		}
		if ch, err := api.Choices(ctx); err != nil || len(ch.Categories) != 0 || len(ch.Currencies) == 0 {
			t.Errorf("Choices: got %+v, %v", ch, err)
		}
		if u, err := api.Usual(ctx, budgets.UsualAsk{Period: budgets.Monthly}); err != nil || u != nil {
			t.Errorf("Usual: got %v, %v", u, err)
		}
		if prop, err := api.Proposal(ctx, budgets.PlanAsk{}); err != nil || len(prop.Rows) != 0 {
			t.Errorf("Proposal: got %d rows, %v", len(prop.Rows), err)
		}
		if _, err := api.AdjustPreview(ctx, budgets.Adjustment{Hundredths: 100}); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("AdjustPreview: got %v, want ErrInvalid", err)
		}
		if co, err := api.CoverOffer(ctx, budgets.CoverAsk{}); err != nil || len(co.Moves) != 0 || len(co.Sources) != 0 {
			t.Errorf("CoverOffer: got %+v, %v", co, err)
		}
		if cl, err := api.Closing(ctx, time.Time{}, ""); err != nil || len(cl.Over) != 0 || len(cl.Raises) != 0 {
			t.Errorf("Closing: got %+v, %v", cl, err)
		}
		if lo, err := api.Leftover(ctx, ""); err != nil || lo.Due || len(lo.Budgets) != 0 {
			t.Errorf("Leftover: got %+v, %v", lo, err)
		}
		if r, err := api.Rules(ctx); err != nil || r.Method != budgets.Simple {
			t.Errorf("Rules: got %+v, %v", r, err)
		}
		if cls, err := api.Classes(ctx); err != nil || len(cls) != 0 {
			t.Errorf("Classes: got %d, %v", len(cls), err)
		}

		// All 25 commands behave cleanly on an empty household.
		before := f.Store.Dump()
		if _, err := api.Edit(ctx, budgets.Edit{Draft: draft("travel", 100), Stamp: "x"}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Edit: got %v, want ErrNotFound", err)
		}
		if _, err := api.Remove(ctx, "gone", "x"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Remove: got %v, want ErrNotFound", err)
		}
		if rec, err := api.SavePlan(ctx, budgets.Plan{}); err != nil || rec.Changed() {
			t.Errorf("SavePlan empty: got %+v, %v", rec, err)
		}
		if _, err := api.AdjustAll(ctx, budgets.Adjustment{Hundredths: 100}); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("AdjustAll: got %v, want ErrInvalid", err)
		}
		if _, err := api.Raise(ctx, budgets.Raise{ID: "gone", Stamp: "x", Amount: usd(100)}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Raise: got %v, want ErrNotFound", err)
		}
		if _, err := api.Release(ctx, "gone", "x", time.Time{}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Release: got %v, want ErrNotFound", err)
		}
		if rec, err := api.CopyRaises(ctx, time.Time{}, []string{"gone"}); err != nil || rec.Changed() {
			t.Errorf("CopyRaises: got %+v, %v", rec, err)
		}
		if rec, err := api.Cover(ctx, budgets.Cover{}); err != nil || rec.Changed() {
			t.Errorf("Cover empty: got %+v, %v", rec, err)
		}
		if rec, err := api.ApplyStandingCovers(ctx); err != nil || rec.Changed() {
			t.Errorf("ApplyStandingCovers: got %+v, %v", rec, err)
		}
		if _, err := api.StopStandingCover(ctx, "gone"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("StopStandingCover: got %v, want ErrNotFound", err)
		}
		if _, err := api.PauseTarget(ctx, "gone", true); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("PauseTarget: got %v, want ErrNotFound", err)
		}
		if _, err := api.StartCarryOver(ctx, "gone", time.Time{}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("StartCarryOver: got %v, want ErrNotFound", err)
		}
		if _, err := api.MoveLeftover(ctx, budgets.MoveLeftover{Month: date(time.February, 1), Amount: usd(100)}); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("MoveLeftover: got %v, want ErrConflict", err)
		}
		if rec, err := api.RemoveIncome(ctx); err != nil || rec.Changed() {
			t.Errorf("RemoveIncome: got %+v, %v", rec, err)
		}
		if _, err := api.Classify(ctx, map[string]budgets.Class{"gone": budgets.Fixed}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Classify: got %v, want ErrNotFound", err)
		}
		if _, err := api.SetMonthlySavings(ctx, "gone", usd(100)); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("SetMonthlySavings: got %v, want ErrNotFound", err)
		}
		if _, err := api.SpreadSavings(ctx, budgets.Spread{Amount: usd(100)}); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("SpreadSavings: got %v, want ErrInvalid", err)
		}
		if _, err := api.MatchGoal(ctx, "gone", usd(100)); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("MatchGoal: got %v, want ErrNotFound", err)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("empty-household errors/no-ops mutated the store")
		}

		// Commands that can succeed on an empty household work cleanly and undo cleanly.
		for _, step := range []struct {
			name string
			run  func() (kernel.Receipt, error)
		}{
			{"Add", func() (kernel.Receipt, error) {
				d := draft("", 5000)
				d.ID, d.Name, d.CategoryIDs, d.NewCategory = "first", "First", nil, "First"
				got, err := api.Add(ctx, d)
				return got.Receipt, err
			}},
			{"SetLeftoverRule", func() (kernel.Receipt, error) { return api.SetLeftoverRule(ctx, budgets.LeftoverRule{}) }},
			{"SkipLeftover", func() (kernel.Receipt, error) { return api.SkipLeftover(ctx, "", date(time.February, 1)) }},
			{"SetIncome", func() (kernel.Receipt, error) {
				return api.SetIncome(ctx, budgets.Income{Kind: budgets.AllIncome, Months: 2})
			}},
			{"SetPoolLeftover", func() (kernel.Receipt, error) { return api.SetPoolLeftover(ctx, true) }},
			{"SetMethod", func() (kernel.Receipt, error) { return api.SetMethod(ctx, budgets.Flex) }},
			{"SetFlexAmount", func() (kernel.Receipt, error) {
				return api.SetFlexAmount(ctx, budgets.FlexAmount{Amount: usd(50000), ForGood: true})
			}},
		} {
			snap := f.Store.Dump()
			rec, err := step.run()
			if err != nil {
				t.Fatalf("empty household %s: %v", step.name, err)
			}
			if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(snap, f.Store.Dump()) {
				t.Fatalf("empty household %s undo: %v", step.name, err)
			}
		}
	})
}
