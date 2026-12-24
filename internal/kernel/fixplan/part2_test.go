// SPDX-License-Identifier: MIT

package fixplan_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
)

// TestCommandsOnEmptyHouseholdAndPart2 checks Answer and Choose on an empty household, with Undo,
// viewer refusal, and commit failure.
func TestCommandsOnEmptyHouseholdAndPart2(t *testing.T) {
	ctx := t.Context()
	h := household(t, "USD", nil)
	if !h.page(t).Empty {
		t.Fatal("expected empty household")
	}
	before := h.Store.Dump()

	for name, run := range map[string]func() (kernel.Receipt, error){
		"Answer": func() (kernel.Receipt, error) { return h.Answer(ctx, fixplan.Match, fixplan.Yes) },
		"Choose": func() (kernel.Receipt, error) { return h.Choose(ctx, fixplan.BabySteps) },
	} {
		h.Identity.Become(domain.RoleViewer)
		if _, err := run(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s by viewer: got %v, want ErrForbidden", name, err)
		}
		h.Identity.Become(domain.RoleOwner)
		h.Store.FailCommits(errors.New("disk full"))
		if _, err := run(); err == nil {
			t.Errorf("%s on failed commit returned nil", name)
		}
		h.Store.FailCommits(nil)
		if !reflect.DeepEqual(before, h.Store.Dump()) {
			t.Fatalf("%s changed store on error", name)
		}
		receipt, err := run()
		if err != nil {
			t.Fatalf("%s on empty household: %v", name, err)
		}
		if _, err := h.Kernel.Undo(ctx, receipt); err != nil || !reflect.DeepEqual(before, h.Store.Dump()) {
			t.Fatalf("%s Undo on empty household: %v", name, err)
		}
	}
}
