// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// Two to-dos of an earlier version are steps of each other. Everything around them can be done and undone, right
// after it and from Activity.
func TestAnOldCircleOfToDosStopsNoUndo(t *testing.T) {
	old := func(t *testing.T) *undoing {
		u := newUndoing(t)
		for id, parent := range map[string]string{"hen": "egg", "egg": "hen"} {
			u.ok(u.app.Store().PutTask(domain.Task{ID: id, Title: id, ParentID: parent, Status: domain.StatusOpen, Priority: domain.PriorityMedium}))
		}
		u.ok(u.app.AfterReversal())
		return u
	}
	parents := func(u *undoing) (hen, egg string) {
		u.t.Helper()
		one, _, err := u.app.Store().GetTask("hen")
		u.ok(err)
		two, _, err := u.app.Store().GetTask("egg")
		u.ok(err)
		return one.ParentID, two.ParentID
	}
	t.Run("removing", func(t *testing.T) {
		u := old(t)
		out, err := u.h.Tasks.Remove(u.ctx, "hen")
		u.ok(err)
		if _, err := u.h.Kernel.Undo(u.ctx, out.Receipt); err != nil {
			t.Fatalf("the Undo right after: %v", err)
		}
		out, err = u.h.Tasks.Remove(u.ctx, "hen")
		u.ok(err)
		u.spend("bakery", "c-food", 3_20)
		if got := u.undo(out.Receipt.EntryID); got != "" {
			t.Errorf("Activity refuses: %q", got)
		}
		if hen, egg := parents(u); hen != "egg" || egg != "hen" {
			t.Errorf("they are not as they were: %q, %q", hen, egg)
		}
	})
	t.Run("taking them apart", func(t *testing.T) {
		u := old(t)
		apart := u.done(u.h.Tasks.Separate(u.ctx, "hen"))
		if hen, egg := parents(u); hen != "" || egg != "hen" {
			t.Fatalf("got %q, %q", hen, egg)
		}
		u.spend("bakery", "c-food", 3_20)
		if got := u.undo(apart.EntryID); got != "" {
			t.Errorf("Activity refuses: %q", got)
		}
	})
}
