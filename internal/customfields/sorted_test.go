// SPDX-License-Identifier: MIT

package customfields

import "testing"

func TestSorted(t *testing.T) {
	defs := []Def{{ID: "a", Order: 2}, {ID: "c"}, {ID: "z", Order: 1}, {ID: "b"}}
	got := ""
	for _, def := range Sorted(defs) {
		got += def.ID
	}
	if got != "bcza" || defs[0].ID != "a" {
		t.Errorf("got %s", got)
	}
}
