// SPDX-License-Identifier: MIT

package styles

import (
	"strings"
	"testing"
)

// The context strip scrolls inside its own box at mid and phone widths, and that
// box clips anything hanging below it. The period menu must lift the clip while
// open, or the pill opens a menu nobody can see.
func TestHeaderBalanceLiftsStripClipForOpenPeriodMenu(t *testing.T) {
	resetSheet()
	registerMobileShell()
	registerHeaderBalance()
	css := Build()
	want := ".topbar .tb-context:has(.period-pop:not(.hidden-menu)){overflow:visible;"
	if !strings.Contains(css, want) {
		t.Errorf("header stylesheet is missing %q", want)
	}
}
