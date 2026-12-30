// SPDX-License-Identifier: MIT

package customfields

import (
	"slices"
	"testing"
)

func TestOfReturnsCopiesOfOneKind(t *testing.T) {
	kept := []Def{
		{ID: "a", EntityType: "goal", Options: []string{"One", "Two"}},
		{ID: "b", EntityType: "budget", Options: []string{"Three"}},
		{ID: "c", EntityType: "goal"},
	}
	got := Of(kept, "goal")
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "c" || !slices.Equal(got[0].Options, kept[0].Options) {
		t.Fatalf("fields for goals: %+v", got)
	}
	got[0].Options[0], got[0].Label = "Changed", "Changed"
	if kept[0].Options[0] != "One" || kept[0].Label != "" {
		t.Errorf("the caller changed what is kept: %+v", kept[0])
	}
	if len(Of(kept, "member")) != 0 || len(Of(nil, "goal")) != 0 {
		t.Error("fields for a kind that has none")
	}
}
