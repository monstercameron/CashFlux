// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"strings"
	"testing"
)

// With a contrast theme the transparent frame of the button gets a colour. The button hangs out of the form, so
// that the edge of the drawer cut the frame open.
func TestAFoldHasNoFrameWithAContrastTheme(t *testing.T) {
	for _, entry := range foldButtonStyle.Sheet().StyleEntries() {
		if strings.Contains(entry.CSS, "forced-colors: active") && strings.Contains(strings.ReplaceAll(entry.CSS, " ", ""), "border-color:Canvas") {
			return
		}
	}
	t.Error("the button has no rule for a contrast theme")
}
