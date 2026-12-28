// SPDX-License-Identifier: MIT

package allocation

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Every allocation command is tested for empty households, errors, viewer refusal, and exact Undo (#339).
func TestAllCommandsErrorViewerUndoAndEmptyHousehold(t *testing.T) {
	// 1. Empty household: every query and command behaves cleanly without panicking.
	ef := kerneltest.New(t)
	eapi := New(ef.Kernel)
	if srcs, err := eapi.Sources(t.Context(), ""); err != nil || len(srcs) != 0 {
		t.Errorf("empty Sources: %v, %v", srcs, err)
	}
	ep, err := eapi.Plan(t.Context(), Ask{Amount: some(500)})
	ok(t, err)
	if ep.Opening.Case != CaseEmpty || ep.Source != nil || ep.CanShare || !ep.CanEdit {
		t.Errorf("empty Plan: %+v", ep)
	}
	if tr, err := eapi.Trial(t.Context(), Ask{Amount: some(500)}, "goal:missing"); err != nil || len(tr.Stops) != 0 {
		t.Errorf("empty Trial: %+v, %v", tr, err)
	}
	er, err := eapi.Rules(t.Context())
	ok(t, err)
	if er.Rules.MixID != MixPlan || !er.CanEdit || len(er.Accounts) != 0 {
		t.Errorf("empty Rules: %+v", er)
	}
	// Empty-household command checks:
	_, err = eapi.Share(t.Context(), Share{ID: "s", Ask: Ask{Amount: some(500)}, Stamp: ep.Stamp})
	refused(t, err, "from", ProblemFrom)
	if _, err := eapi.Transferred(t.Context(), "missing", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Transferred: %v", err)
	}
	if _, err := eapi.Forget(t.Context(), "missing", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Forget: %v", err)
	}
	if _, err := eapi.LeaveOut(t.Context(), "goal:missing", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty LeaveOut: %v", err)
	}
	// SetRules, AddMix, RemoveMix work cleanly on an empty household.
	erRules := er.Rules
	erRules.Split = Order
	if _, err := eapi.SetRules(t.Context(), erRules); err != nil {
		t.Errorf("empty SetRules: %v", err)
	}
	if _, err := eapi.AddMix(t.Context(), Mix{ID: "m1", Name: "Empty\nMix\x00", Weights: Weights{Debt: 10}}); err != nil {
		t.Errorf("empty AddMix: %v", err)
	}
	if _, err := eapi.RemoveMix(t.Context(), "missing", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty RemoveMix missing: %v", err)
	}
	er2, err := eapi.Rules(t.Context())
	ok(t, err)
	if name := er2.Mixes[len(er2.Mixes)-1].Name; name != "Empty Mix" {
		t.Errorf("the mix is called %q", name)
	}
	if _, err := eapi.RemoveMix(t.Context(), "m1", er2.Mixes[len(er2.Mixes)-1].Stamp); err != nil {
		t.Errorf("empty RemoveMix: %v", err)
	}

	// 2. Undo for every one of the 7 commands restores the exact dataset (excluding history).
	h, ask := start(t)
	undoCheck := func(name string, run func() (kernel.Receipt, error)) {
		t.Helper()
		snap := h.withoutHistory()
		receipt, err := run()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if reflect.DeepEqual(h.withoutHistory(), snap) {
			t.Fatalf("%s did not change the store", name)
		}
		if _, err := h.Undo(t.Context(), receipt); err != nil {
			t.Fatalf("%s undo: %v", name, err)
		}
		if !reflect.DeepEqual(h.withoutHistory(), snap) {
			t.Errorf("%s undo did not restore the store", name)
		}
	}

	undoCheck("Share", func() (kernel.Receipt, error) {
		return h.Share(t.Context(), Share{ID: "s-undo", Ask: ask, Stamp: h.plan(t, ask).Stamp})
	})
	h.share(t, "s-keep", ask)
	w := h.plan(t, Ask{}).Waiting[0]
	undoCheck("Transferred", func() (kernel.Receipt, error) { return h.Transferred(t.Context(), w.ID, w.Stamp) })
	undoCheck("Forget", func() (kernel.Receipt, error) { return h.Forget(t.Context(), w.ID, w.Stamp) })
	undoCheck("LeaveOut", func() (kernel.Receipt, error) { return h.LeaveOut(t.Context(), "goal:trip", true) })

	rules := h.form(t).Rules
	rules.Split = Order
	undoCheck("SetRules", func() (kernel.Receipt, error) { return h.SetRules(t.Context(), rules) })

	mix := Mix{ID: "m-undo", Name: "Custom Undo", Weights: Weights{Debt: 20, Goal: 10}}
	undoCheck("AddMix", func() (kernel.Receipt, error) { return h.AddMix(t.Context(), mix) })
	if _, err := h.AddMix(t.Context(), mix); err != nil {
		t.Fatal(err)
	}
	form := h.form(t)
	own := form.Mixes[len(form.Mixes)-1]
	undoCheck("RemoveMix", func() (kernel.Receipt, error) { return h.RemoveMix(t.Context(), own.ID, own.Stamp) })

	// 3. Viewer without rights: every one of the 7 commands is refused with ErrForbidden and leaves the store intact.
	h.Identity.Become(domain.RoleViewer)
	snap := h.withoutHistory()
	planStamp := h.plan(t, ask).Stamp
	for name, err := range map[string]error{
		"Share": func() error {
			_, err := h.Share(t.Context(), Share{ID: "v", Ask: ask, Stamp: planStamp})
			return err
		}(),
		"Transferred": func() error { _, err := h.Transferred(t.Context(), w.ID, w.Stamp); return err }(),
		"Forget":      func() error { _, err := h.Forget(t.Context(), w.ID, w.Stamp); return err }(),
		"LeaveOut":    func() error { _, err := h.LeaveOut(t.Context(), "goal:trip", true); return err }(),
		"SetRules":    func() error { _, err := h.SetRules(t.Context(), h.form(t).Rules); return err }(),
		"AddMix": func() error {
			_, err := h.AddMix(t.Context(), Mix{ID: "v", Name: "V", Weights: Weights{Debt: 10}})
			return err
		}(),
		"RemoveMix": func() error { _, err := h.RemoveMix(t.Context(), own.ID, own.Stamp); return err }(),
	} {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("viewer %s: %v, want ErrForbidden", name, err)
		}
	}
	if !reflect.DeepEqual(h.withoutHistory(), snap) {
		t.Error("a viewer changed the store")
	}
}
