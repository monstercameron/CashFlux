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
	if got, want := describeDroppedEntry(entry), (settings.DroppedChange{Kind: "undone", Name: "Rent"}); got != want {
		t.Errorf("undo named %+v, want %+v", got, want)
	}
	entry.Action = auditlog.ActionRedone
	if got, want := describeDroppedEntry(entry), (settings.DroppedChange{Kind: "redone", Name: "Rent"}); got != want {
		t.Errorf("redo named %+v, want %+v", got, want)
	}
}
