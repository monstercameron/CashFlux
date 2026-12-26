// SPDX-License-Identifier: MIT

package todo

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
)

func TestRowKeyIgnoresParentPointerAddress(t *testing.T) {
	makeRow := func(parentID, title string) tasks.Row {
		return tasks.Row{
			ID:      "step-1",
			Wording: tasks.Wording{Title: "Check statements"},
			Parent:  &tasks.Parent{ID: parentID, Wording: tasks.Wording{Title: title}},
		}
	}
	a := makeRow("p1", "Close month")
	b := makeRow("p1", "Close month")
	if a.Parent == b.Parent {
		t.Fatal("test setup: expected distinct Parent pointers")
	}
	if rowKey(a) != rowKey(b) {
		t.Fatalf("equal rows with freshly allocated Parent pointers produced different keys: %q vs %q", rowKey(a), rowKey(b))
	}
	if rowKey(a) == rowKey(makeRow("p2", "Close month")) {
		t.Fatal("expected different key when Parent ID changes")
	}
	noParent := a
	noParent.Parent = nil
	if rowKey(a) == rowKey(noParent) {
		t.Fatal("expected different key when Parent changes between nil and non-nil")
	}
}
