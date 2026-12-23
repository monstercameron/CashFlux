// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import "testing"

// A label or the focus finds only the first element with an id. The household has two things to decide
// now, each with a button of its own, and more in the list beside the page.
func TestNoIDTwice(t *testing.T) {
	for address, text := range map[string]string{"/": "Electricity of $96 is due tomorrow.", "/?open=look": "“Buy paint” is marked as important."} {
		s := household(t).open(t, address)
		s.WaitFor("the page", has(s, text))
		seen := map[string]bool{}
		for _, el := range s.QueryAll("[id]") {
			id, _ := el.Attr("id")
			if seen[id] {
				t.Errorf("%s has two elements with the id %q", address, id)
			}
			seen[id] = true
		}
	}
}
