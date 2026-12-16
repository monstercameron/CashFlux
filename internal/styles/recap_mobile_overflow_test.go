// SPDX-License-Identifier: MIT

package styles

import (
	"regexp"
	"strings"
	"testing"
)

// TestRecapValueStaysClampedAtNarrowWidths guards the Monthly recap headline
// value on phones and compact panes: a long value (a bank-imported payee with few
// spaces) must wrap to two lines and ellipsize, never paint outside its cell. The
// rules are registered in install order so the narrow-width media rules compose
// over the base rule exactly as they do in the app.
func TestRecapValueStaysClampedAtNarrowWidths(t *testing.T) {
	resetSheet()
	registerRecapSurface()
	registerLane3Dashboard()
	registerDashboardReadability()
	css := Build()

	// No .cf-recap-val rule — bare or :where()-prefixed, inside any media query —
	// may release the clamp's overflow, or the clamped lines spill over the cell.
	if m := regexp.MustCompile(`\.cf-recap-val\{[^}]*overflow:visible`).FindString(css); m != "" {
		t.Errorf("a .cf-recap-val rule sets overflow:visible, which defeats the two-line clamp: %q", m)
	}
	if m := regexp.MustCompile(`\.cf-recap-val\{[^}]*text-overflow:clip`).FindString(css); m != "" {
		t.Errorf("a .cf-recap-val rule drops the ellipsis: %q", m)
	}

	base := regexp.MustCompile(`(^|\})\.cf-recap-val\{[^}]*\}`).FindString(css)
	if base == "" {
		t.Fatal("base .cf-recap-val rule missing")
	}
	for _, want := range []string{
		"display:-webkit-box;",
		"-webkit-line-clamp:2;",
		"overflow:hidden;",
		"text-overflow:ellipsis;",
		"overflow-wrap:anywhere;",
	} {
		if !strings.Contains(base, want) {
			t.Errorf("base .cf-recap-val rule missing %q; got %q", want, base)
		}
	}

	// The narrow-width rule (both rail-state emissions) still lets the value wrap
	// anywhere, so a long unbroken token cannot widen its cell.
	narrow := regexp.MustCompile(`@media \(max-width: \d+px\)\{[^{}]*\.cf-recap-val\{[^}]*\}`).FindAllString(css, -1)
	if len(narrow) < 2 {
		t.Fatalf("want the narrow .cf-recap-val rule for both rail states, got %d: %q", len(narrow), narrow)
	}
	for _, r := range narrow {
		if !strings.Contains(r, "overflow-wrap:anywhere;") || !strings.Contains(r, "white-space:normal;") {
			t.Errorf("narrow .cf-recap-val rule should wrap anywhere: %q", r)
		}
	}

	// Grid/flex children must be able to shrink below their content width.
	if !strings.Contains(css, ".cf-recap-stat{display:flex;flex-direction:column;gap:var(--space-1);min-width:0;") {
		t.Error(".cf-recap-stat must keep min-width:0 so long values cannot widen their column")
	}
}
