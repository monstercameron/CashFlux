// SPDX-License-Identifier: MIT

package websync

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Undoing a posting of many bills changes many payments. It is named as the undo that it is, and not as
// a change of many payments or as the posting itself.
func TestADroppedUndoIsNamedAsAnUndo(t *testing.T) {
	entry := auditlog.Entry{ID: "u", Command: "recurring.postDue.undo", Action: auditlog.ActionUndone, Undoes: []string{"p"}}
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		entry.Changes = append(entry.Changes, auditlog.RecordChange{Table: "transactions", ID: id, Name: "Rent", Before: "x"})
	}
	all := []string{"Rent", "Rent", "Rent", "Rent", "Rent"}
	if got, want := describeDroppedEntry(entry), (settings.DroppedChange{Kind: "undone", Name: "Rent", Count: 5, Payments: all}); !sameDrop(got, want) {
		t.Errorf("undo named %+v, want %+v", got, want)
	}
	entry.Action = auditlog.ActionRedone
	if got, want := describeDroppedEntry(entry), (settings.DroppedChange{Kind: "redone", Name: "Rent", Count: 5, Payments: all}); !sameDrop(got, want) {
		t.Errorf("redo named %+v, want %+v", got, want)
	}
}

// A saved value has no name, so undoing its change is told by the kind of value, never by the name of a table.
func TestADroppedUndoOfASavedValueIsNamedByItsKind(t *testing.T) {
	change := auditlog.Entry{ID: "c", Command: "budgets.setLeftoverRule", Action: "updated", EntityType: "appkv", Changes: auditlog.Changes{
		{Table: "appkv", ID: "cashflux:budgets:sweepconfig", Before: "x", After: "y"},
	}}
	undo := change
	undo.ID, undo.Command, undo.Action, undo.Undoes = "u", "budgets.setLeftoverRule.undo", auditlog.ActionUndone, []string{"c"}
	want := describeDroppedEntry(change)
	if got := describeDroppedEntry(undo); !sameDrop(got, want) || got.Name != "" || got.Kind == "" {
		t.Errorf("undo named %+v, and the change itself %+v", got, want)
	}
}
