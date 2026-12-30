// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

// "Show all 4" and "Other amount" reach out of their drawer, so that their words end where the figures end. With a
// contrast theme they have an edge, and the drawer cut it off.
func TestNoButtonReachesOutWithAContrastTheme(t *testing.T) {
	for name, sheet := range map[string]css.Sheet{"the action beside a title": css.Style(wordsAtEdge), "the actions of a row": rowActionsStyle.Sheet()} {
		reaches, stays := 0, 0
		for _, entry := range sheet.StyleEntries() {
			rule := strings.ReplaceAll(entry.CSS, " ", "")
			if !strings.Contains(rule, `data-bare="true"`) {
				continue
			}
			if strings.Contains(rule, "forced-colors:active") && strings.Contains(rule, "margin-inline-end:0") {
				stays++
			} else if strings.Contains(rule, "margin-inline-end:") {
				reaches++
			}
		}
		if reaches == 0 || stays < reaches {
			t.Errorf("%s: %d rules let a button reach out, %d keep it in with a contrast theme", name, reaches, stays)
		}
	}
}
