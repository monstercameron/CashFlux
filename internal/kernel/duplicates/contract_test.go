// SPDX-License-Identifier: MIT

package duplicates_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// Every query and command of duplicates handles an empty household cleanly, and a viewer cannot mutate
// through Merge, KeepApart, or AskAgain.
func TestDuplicatesEmptyHouseholdAndViewer(t *testing.T) {
	ctx := t.Context()

	empty := kerneltest.New(t)
	emptyAPI := duplicates.New(empty.Kernel)
	p, err := emptyAPI.Page(ctx, duplicates.View{})
	if err != nil || p.Answer.Case != duplicates.None || !p.CanEdit || len(p.Likely) != 0 || len(p.Unclear) != 0 || len(p.Kept) != 0 {
		t.Fatalf("empty Page: %+v, %v", p, err)
	}
	if _, err := emptyAPI.Compare(ctx, "missing", nil); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty Compare: %v", err)
	}
	if _, err := emptyAPI.Merge(ctx, duplicates.Merge{}); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("empty Merge: %v", err)
	}
	if _, err := emptyAPI.KeepApart(ctx, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("empty KeepApart: %v", err)
	}
	if _, err := emptyAPI.AskAgain(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty AskAgain: %v", err)
	}

	f, api := household(t, typed("typed", 10), filed("filed", 10))
	c := compare(t, api, "typed")
	f.Identity.Become(domain.RoleViewer)
	if vp := pageOf(t, api, ""); vp.CanEdit {
		t.Error("Page.CanEdit for viewer")
	}
	if vc := compare(t, api, "typed"); vc.CanEdit {
		t.Error("Compare.CanEdit for viewer")
	}
	if _, err := api.Merge(ctx, duplicates.Merge{Group: c.Entries, TickedIDs: c.Ticked}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer Merge: %v", err)
	}
	if _, err := api.KeepApart(ctx, c.Entries); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer KeepApart: %v", err)
	}
	if _, err := api.AskAgain(ctx, "typed"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer AskAgain: %v", err)
	}
}

// KeepApart and AskAgain both round-trip cleanly through Undo.
func TestKeepApartAndAskAgainUndo(t *testing.T) {
	ctx := t.Context()
	f, api := household(t, typed("typed", 10), filed("filed", 10))
	c := compare(t, api, "typed")

	keepRec, err := api.KeepApart(ctx, c.Entries)
	if err != nil {
		t.Fatal(err)
	}
	if p := pageOf(t, api, ""); len(p.Kept) != 1 || len(p.Likely) != 0 {
		t.Fatalf("after KeepApart: %+v", p)
	}
	if _, err := f.Undo(ctx, keepRec); err != nil {
		t.Fatalf("Undo KeepApart: %v", err)
	}
	if p := pageOf(t, api, ""); len(p.Kept) != 0 || len(p.Likely) != 1 {
		t.Fatalf("after Undo KeepApart: %+v", p)
	}

	if _, err := api.KeepApart(ctx, c.Entries); err != nil {
		t.Fatal(err)
	}
	askRec, err := api.AskAgain(ctx, "typed")
	if err != nil {
		t.Fatal(err)
	}
	if p := pageOf(t, api, ""); len(p.Kept) != 0 || len(p.Likely) != 1 {
		t.Fatalf("after AskAgain: %+v", p)
	}
	if _, err := f.Undo(ctx, askRec); err != nil {
		t.Fatalf("Undo AskAgain: %v", err)
	}
	if p := pageOf(t, api, ""); len(p.Kept) != 1 || len(p.Likely) != 0 {
		t.Fatalf("after Undo AskAgain: %+v", p)
	}
}
