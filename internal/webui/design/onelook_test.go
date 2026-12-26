// SPDX-License-Identifier: MIT

package design

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

// titleInBar's tabbed overlap rule must exclude desktop opening headers so tabs never cover [data-subrow].
func TestOpeningHeadExcludedFromTabbedOverlapRule(t *testing.T) {
	rendered := css.RenderGlobalCSS(titleInBar())
	want := `header:not([data-opening-head="true"]):has(+ div > [role="tablist"]):has([data-scope], [data-actions] > *)`
	if !strings.Contains(rendered, want) {
		t.Errorf("missing %s in:\n%s", want, rendered)
	}
	bad := `header:has(+ div > [role="tablist"]):has([data-scope], [data-actions] > *)`
	if strings.Contains(rendered, bad) {
		t.Errorf("unexpected unfiltered selector %s in:\n%s", bad, rendered)
	}
	wrap := `[data-opening-head="true"] > [data-actions]`
	if !strings.Contains(rendered, wrap) || !strings.Contains(rendered, "flex-wrap:wrap") {
		t.Errorf("missing wrapping rule for opening header actions in:\n%s", rendered)
	}
}
