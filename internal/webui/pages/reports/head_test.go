// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package reports_test

import "testing"

// The shared filters grow into all the room of the line they are in. Straight in the head they went to a
// second line under the time, with the links of the page between the two.
func TestFiltersStandBesideTheTime(t *testing.T) {
	s := real(t, "/reports")
	s.WaitFor("the filters", func() bool { return len(s.QueryAll("[data-scope] #filters-open")) == 1 })
	// The filters are a box with a row in it. The third box is the one that holds them to their own width.
	if len(s.QueryAll("[data-scope] div div div #filters-open")) != 1 {
		t.Error("the filters stand straight in the head, where they take a whole line")
	}
}
