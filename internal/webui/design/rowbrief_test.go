// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// "Open" stood alone on a line between a step and what the step is good for.
func TestABriefReadingStaysBesideTheTitle(t *testing.T) {
	for reading, brief := range map[string]bool{"Open": true, "Needs an account first": false} {
		rules := rulesOfRow(t, design.Row{ID: "a", Title: "Set a budget", Detail: "So that you see it early.", Reading: reading, BriefReading: brief})
		want := map[bool]string{true: "false", false: "true"}[brief]
		rules(`<li[^>]*data-row="a"[^>]*data-figure="`+want+`"[^>]*>`, "")
		beside := rules(`<div[^>]*data-moves="`+want+`"[^>]*>`, "@container (min-width: 14.001rem) and (max-width: 18rem)")
		if !strings.Contains(beside, "grid-column:4;grid-row:1") {
			t.Errorf("%q has only these rules in a narrow list: %q", reading, beside)
		}
	}
}
