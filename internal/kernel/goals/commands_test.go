// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Every goals command is tested for empty households, errors, viewer refusal, and exact Undo (#327).
func TestAllCommandsErrorViewerUndoAndEmptyHousehold(t *testing.T) {
	// 1. Empty household: every query and command behaves cleanly without panicking.
	efiles := &kerneltest.Files{}
	ef := kerneltest.New(t, kerneltest.WithFiles(efiles))
	eapi := New(ef.Kernel)
	if page, err := eapi.Page(t.Context(), View{}); err != nil || !page.CanEdit || page.Opening != nil || len(page.Groups) != 0 {
		t.Errorf("empty Page: %+v, %v", page, err)
	}
	if _, err := eapi.Goal(t.Context(), "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Goal: %v", err)
	}
	if prop, err := eapi.Proposal(t.Context(), ProposalAsk{ID: "p"}); err != nil || prop.Case != ProposalNoAccount {
		t.Errorf("empty Proposal: %+v, %v", prop, err)
	}
	if prev, err := eapi.PreviewSetAside(t.Context(), SetAside{}); err != nil || prev != nil {
		t.Errorf("empty PreviewSetAside: %+v, %v", prev, err)
	}
	if ch, err := eapi.Choices(t.Context()); err != nil || ch.Currency != "USD" || len(ch.Accounts) != 0 {
		t.Errorf("empty Choices: %+v, %v", ch, err)
	}
	if _, err := eapi.Outcome(t.Context(), OutcomeAsk{GoalID: "missing"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Outcome: %v", err)
	}
	if _, err := eapi.Trial(t.Context(), "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Trial: %v", err)
	}
	if ord, err := eapi.Order(t.Context(), nil); err != nil || len(ord) != 0 {
		t.Errorf("empty Order: %+v, %v", ord, err)
	}
	if ru, err := eapi.RoundUps(t.Context()); err != nil || ru.Rule.On {
		t.Errorf("empty RoundUps: %+v, %v", ru, err)
	}

	// Empty-household command checks for all 22 commands:
	if _, err := eapi.SetAsideAll(t.Context(), Plan{ID: "p"}); codeOf(err) != ProblemEmpty {
		t.Errorf("empty SetAsideAll: %v", err)
	}
	if _, err := eapi.SetAside(t.Context(), SetAside{ID: "a", GoalID: "missing", Amount: some(100)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty SetAside: %v", err)
	}
	if _, err := eapi.TakeOut(t.Context(), TakeOut{ID: "o", GoalID: "missing", Amount: some(100)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty TakeOut: %v", err)
	}
	if _, err := eapi.Locate(t.Context(), Locate{ID: "l", GoalID: "missing", AccountID: "a", Amount: some(100)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Locate: %v", err)
	}
	if _, err := eapi.TakeBack(t.Context(), "missing", "e"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty TakeBack: %v", err)
	}
	if _, err := eapi.Edit(t.Context(), Edit{Draft: draft()}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Edit: %v", err)
	}
	if _, err := eapi.Remove(t.Context(), "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Remove: %v", err)
	}
	if _, err := eapi.AnswerDebt(t.Context(), "missing", "car", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty AnswerDebt: %v", err)
	}
	if _, err := eapi.SetPlan(t.Context(), "missing", some(100)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty SetPlan: %v", err)
	}
	if _, err := eapi.SetDay(t.Context(), "missing", on(2026, 12, 31)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty SetDay: %v", err)
	}
	if _, err := eapi.Pause(t.Context(), "missing", on(2026, 4, 1)); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Pause: %v", err)
	}
	if _, err := eapi.Resume(t.Context(), "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Resume: %v", err)
	}
	if _, err := eapi.Finish(t.Context(), "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Finish: %v", err)
	}
	if _, err := eapi.Reopen(t.Context(), "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Reopen: %v", err)
	}
	if _, err := eapi.SetDone(t.Context(), "missing", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty SetDone: %v", err)
	}
	if _, err := eapi.CheckIn(t.Context(), "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty CheckIn: %v", err)
	}
	if _, err := eapi.AddPhoto(t.Context(), "missing", Photo{FileID: "p", Name: "p.png", Data: picture(t, 1)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty AddPhoto: %v", err)
	}
	if _, err := eapi.SetPhoto(t.Context(), "missing", "p"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty SetPhoto: %v", err)
	}
	if _, err := eapi.SetPhotoText(t.Context(), "missing", "hi"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty SetPhotoText: %v", err)
	}
	if _, err := eapi.SetOrder(t.Context(), nil); err != nil {
		t.Errorf("empty SetOrder: %v", err)
	}
	if _, err := eapi.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "missing"}); codeOf(err) != ProblemRoundUpGoal {
		t.Errorf("empty SetRoundUps on: %v", err)
	}
	if _, err := eapi.SetRoundUps(t.Context(), RoundUpRule{GoalID: "missing"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty SetRoundUps off: %v", err)
	}
	if _, err := eapi.SetOrder(t.Context(), []string{"missing"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty SetOrder of a goal that is gone: %v", err)
	}
	// Add works on an empty household.
	ed := draft()
	ed.AccountID, ed.OwnerID, ed.CategoryID = "", Shared, ""
	if _, err := eapi.Add(t.Context(), ed); err != nil {
		t.Errorf("empty Add: %v", err)
	}

	// 2. Undo for every one of the 22 commands restores the exact dataset (excluding history).
	files := &kerneltest.Files{}
	f := kerneltest.New(t, kerneltest.WithFiles(files))
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(500000)},
		domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: usd(500000)},
		loan("car", "Car loan", 120000),
	)
	moneyGoal := wish("trip", on(2026, 6, 30), at("savings", 20000))
	moneyGoal.CurrentAmount = usd(10000)
	moneyGoal.FundingOrder = 1
	secondGoal := wish("second", on(2026, 9, 30))
	secondGoal.FundingOrder = 2
	debtGoal := wish("payoff", on(2026, 6, 30))
	debtGoal.Name = "Pay off the car loan"
	onceGoal := domain.Goal{ID: "once", Name: "Pass exam", Kind: domain.GoalKindMilestone, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
	habitGoal := domain.Goal{ID: "habit", Name: "Walk", Kind: domain.GoalKindHabit, HabitTarget: 3, HabitCadence: domain.CadenceWeekly, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
	kerneltest.Seed(t, f, kernel.Goals, moneyGoal, secondGoal, debtGoal, onceGoal, habitGoal)
	area := New(f.Kernel)

	withoutHistory := func() map[string]map[string]string {
		out := f.Store.Dump()
		delete(out, kernel.History.Table())
		return out
	}
	undoCheck := func(name string, run func() (kernel.Receipt, error)) {
		t.Helper()
		snap := withoutHistory()
		receipt, err := run()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if reflect.DeepEqual(withoutHistory(), snap) {
			t.Fatalf("%s did not change the store", name)
		}
		if _, err := f.Undo(t.Context(), receipt); err != nil {
			t.Fatalf("%s undo: %v", name, err)
		}
		if !reflect.DeepEqual(withoutHistory(), snap) {
			t.Errorf("%s undo did not restore the store", name)
		}
	}

	prop, err := area.Proposal(t.Context(), ProposalAsk{ID: "plan-undo"})
	ok(t, err)
	undoCheck("SetAsideAll", func() (kernel.Receipt, error) { return area.SetAsideAll(t.Context(), prop.Plan) })
	undoCheck("SetAside", func() (kernel.Receipt, error) {
		a, err := area.SetAside(t.Context(), SetAside{ID: "sa-u", GoalID: "trip", AccountID: "savings", Amount: some(5000)})
		return a.Receipt, err
	})
	undoCheck("TakeOut", func() (kernel.Receipt, error) {
		return area.TakeOut(t.Context(), TakeOut{ID: "to-u", GoalID: "trip", AccountID: "savings", Amount: some(5000)})
	})
	undoCheck("Locate", func() (kernel.Receipt, error) {
		return area.Locate(t.Context(), Locate{ID: "loc-u", GoalID: "trip", AccountID: "savings", Amount: some(5000)})
	})
	if _, err := area.SetAside(t.Context(), SetAside{ID: "tb-entry", GoalID: "trip", AccountID: "savings", Amount: some(5000)}); err != nil {
		t.Fatal(err)
	}
	undoCheck("TakeBack", func() (kernel.Receipt, error) { return area.TakeBack(t.Context(), "trip", "tb-entry") })

	addDraft := draft()
	addDraft.ID, addDraft.AccountID, addDraft.OwnerID, addDraft.CategoryID = "added", "savings", Shared, ""
	undoCheck("Add", func() (kernel.Receipt, error) { return area.Add(t.Context(), addDraft) })

	loaded, err := area.Goal(t.Context(), "trip")
	ok(t, err)
	edited := Edit{Draft: loaded.Form.Draft, Stamp: loaded.Form.Stamp}
	edited.Name = "Trip Edited"
	undoCheck("Edit", func() (kernel.Receipt, error) { return area.Edit(t.Context(), edited) })

	undoCheck("Remove", func() (kernel.Receipt, error) {
		fr, err := area.Remove(t.Context(), "second")
		return fr.Receipt, err
	})
	undoCheck("AnswerDebt", func() (kernel.Receipt, error) {
		fr, err := area.AnswerDebt(t.Context(), "payoff", "car", true)
		return fr.Receipt, err
	})
	undoCheck("SetPlan", func() (kernel.Receipt, error) { return area.SetPlan(t.Context(), "trip", some(40000)) })
	undoCheck("SetDay", func() (kernel.Receipt, error) { return area.SetDay(t.Context(), "trip", on(2026, 12, 31)) })
	undoCheck("Pause", func() (kernel.Receipt, error) { return area.Pause(t.Context(), "trip", on(2026, 5, 1)) })

	if _, err := area.Pause(t.Context(), "trip", on(2026, 5, 1)); err != nil {
		t.Fatal(err)
	}
	undoCheck("Resume", func() (kernel.Receipt, error) { return area.Resume(t.Context(), "trip") })
	if _, err := area.Resume(t.Context(), "trip"); err != nil {
		t.Fatal(err)
	}

	undoCheck("Finish", func() (kernel.Receipt, error) {
		fr, err := area.Finish(t.Context(), "second")
		return fr.Receipt, err
	})
	if _, err := area.Finish(t.Context(), "second"); err != nil {
		t.Fatal(err)
	}
	undoCheck("Reopen", func() (kernel.Receipt, error) { return area.Reopen(t.Context(), "second") })
	if _, err := area.Reopen(t.Context(), "second"); err != nil {
		t.Fatal(err)
	}

	undoCheck("SetDone", func() (kernel.Receipt, error) { return area.SetDone(t.Context(), "once", true) })
	undoCheck("CheckIn", func() (kernel.Receipt, error) { return area.CheckIn(t.Context(), "habit") })

	undoCheck("AddPhoto", func() (kernel.Receipt, error) {
		return area.AddPhoto(t.Context(), "trip", Photo{FileID: "pic1", Name: "pic1.png", Data: picture(t, 1), Text: "Beach"})
	})
	if _, err := area.AddPhoto(t.Context(), "trip", Photo{FileID: "pic2", Name: "pic2.png", Data: picture(t, 2), Text: "Lake"}); err != nil {
		t.Fatal(err)
	}
	undoCheck("SetPhoto", func() (kernel.Receipt, error) { return area.SetPhoto(t.Context(), "trip", "") })
	undoCheck("SetPhotoText", func() (kernel.Receipt, error) { return area.SetPhotoText(t.Context(), "trip", "Updated") })
	undoCheck("SetOrder", func() (kernel.Receipt, error) { return area.SetOrder(t.Context(), []string{"second", "trip"}) })
	undoCheck("SetRoundUps", func() (kernel.Receipt, error) {
		return area.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "trip"})
	})

	// 3. Viewer without rights: every one of the 22 commands is refused with ErrForbidden and leaves the store intact.
	f.Identity.Become(domain.RoleViewer)
	snap := withoutHistory()
	for name, err := range map[string]error{
		"SetAsideAll": func() error { _, err := area.SetAsideAll(t.Context(), prop.Plan); return err }(),
		"SetAside": func() error {
			_, err := area.SetAside(t.Context(), SetAside{ID: "v", GoalID: "trip", AccountID: "savings", Amount: some(100)})
			return err
		}(),
		"TakeOut": func() error {
			_, err := area.TakeOut(t.Context(), TakeOut{ID: "v", GoalID: "trip", AccountID: "savings", Amount: some(100)})
			return err
		}(),
		"Locate": func() error {
			_, err := area.Locate(t.Context(), Locate{ID: "v", GoalID: "trip", AccountID: "savings", Amount: some(100)})
			return err
		}(),
		"TakeBack":   func() error { _, err := area.TakeBack(t.Context(), "trip", "tb-entry"); return err }(),
		"Add":        func() error { _, err := area.Add(t.Context(), addDraft); return err }(),
		"Edit":       func() error { _, err := area.Edit(t.Context(), edited); return err }(),
		"Remove":     func() error { _, err := area.Remove(t.Context(), "second"); return err }(),
		"AnswerDebt": func() error { _, err := area.AnswerDebt(t.Context(), "payoff", "car", true); return err }(),
		"SetPlan":    func() error { _, err := area.SetPlan(t.Context(), "trip", some(100)); return err }(),
		"SetDay":     func() error { _, err := area.SetDay(t.Context(), "trip", time.Time{}); return err }(),
		"Pause":      func() error { _, err := area.Pause(t.Context(), "trip", on(2026, 5, 1)); return err }(),
		"Resume":     func() error { _, err := area.Resume(t.Context(), "trip"); return err }(),
		"Finish":     func() error { _, err := area.Finish(t.Context(), "trip"); return err }(),
		"Reopen":     func() error { _, err := area.Reopen(t.Context(), "trip"); return err }(),
		"SetDone":    func() error { _, err := area.SetDone(t.Context(), "once", true); return err }(),
		"CheckIn":    func() error { _, err := area.CheckIn(t.Context(), "habit"); return err }(),
		"AddPhoto": func() error {
			_, err := area.AddPhoto(t.Context(), "trip", Photo{FileID: "v", Name: "v.png", Data: picture(t, 1)})
			return err
		}(),
		"SetPhoto":     func() error { _, err := area.SetPhoto(t.Context(), "trip", ""); return err }(),
		"SetPhotoText": func() error { _, err := area.SetPhotoText(t.Context(), "trip", "no"); return err }(),
		"SetOrder":     func() error { _, err := area.SetOrder(t.Context(), []string{"trip"}); return err }(),
		"SetRoundUps":  func() error { _, err := area.SetRoundUps(t.Context(), RoundUpRule{}); return err }(),
	} {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("viewer %s: %v, want ErrForbidden", name, err)
		}
	}
	if !reflect.DeepEqual(withoutHistory(), snap) {
		t.Error("a viewer changed the store")
	}
}
