// SPDX-License-Identifier: MIT

package categorytree

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestBreakCycles(t *testing.T) {
	cats := []domain.Category{
		{ID: "aa", Name: "A", ParentID: "cc"},
		{ID: "bb", Name: "B", ParentID: "aa"},
		{ID: "cc", Name: "C", ParentID: "bb"},
		{ID: "dd", Name: "D", ParentID: "cc"},
		{ID: "self", Name: "Self", ParentID: "self"},
		{ID: "gone", Name: "Gone", ParentID: "missing"},
		{ID: "top", Name: "Top"},
		{ID: "sub", Name: "Sub", ParentID: "top"},
	}
	cleaned, changed := BreakCycles(cats)
	if len(changed) != 2 {
		t.Fatalf("changed = %d, want 2 (aa, self): %+v", len(changed), changed)
	}
	if cats[0].ParentID != "cc" {
		t.Fatal("BreakCycles mutated the input slice")
	}
	got := map[string]string{}
	for _, c := range cleaned {
		got[c.ID] = c.ParentID
	}
	want := map[string]string{"aa": "", "bb": "aa", "cc": "bb", "dd": "cc", "self": "", "gone": "missing", "top": "", "sub": "top"}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s parent = %q, want %q", id, got[id], w)
		}
	}
	again, changedAgain := BreakCycles(cleaned)
	if len(changedAgain) != 0 || len(again) != len(cleaned) {
		t.Fatalf("second BreakCycles changed %d items, want 0", len(changedAgain))
	}
}
