// SPDX-License-Identifier: MIT

package duplicates

import "testing"

// A browser draws the first card twice. The second time took the focus, and the page opened scrolled down.
func TestOnlyAnotherCardTakesTheFocus(t *testing.T) {
	d := &deck{}
	for i, c := range []struct {
		card string
		want bool
	}{{"", false}, {"group a", false}, {"group a", false}, {"group b", true}, {"group b", true}, {"group a", true}} {
		if got := d.another(c.card); got != c.want {
			t.Errorf("card %d, %q: %v, want %v", i, c.card, got, c.want)
		}
	}
}
