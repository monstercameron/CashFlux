// SPDX-License-Identifier: MIT

package styles

import (
	"strings"
	"testing"
)

func TestR10WCategoryAndSubmenuStyles(t *testing.T) {
	resetSheet()
	registerR10W()
	css := Build()
	for _, want := range []string{
		".td-cat-uncategorized{color:var(--text-dim);}",
		".add-submenu{position:absolute;left:calc(100% - 2px);",
		"max-height:calc(100vh - 16px);overflow-y:auto;",
		".add-menu.open-left .add-submenu{left:auto;right:calc(100% - 2px);}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("R10W CSS missing %q", want)
		}
	}
}

// A capped overflow menu scrolls, so a submenu left floating beside it is clipped
// and cannot be clicked. The inline rule has to follow the side-placement rule,
// which has the same specificity.
func TestCappedMenusOpenSubmenusInline(t *testing.T) {
	resetSheet()
	registerR10W()
	css := Build()
	side := strings.Index(css, ".add-menu.open-left .add-submenu{")
	inline := strings.Index(css, ".add-menu.is-capped .add-submenu{position:static;")
	if side < 0 || inline < 0 || inline < side {
		t.Fatalf("inline submenu rule at %d, side rule at %d; want both, inline last", inline, side)
	}
}
