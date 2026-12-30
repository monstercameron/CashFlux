// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

// On an empty page the choice of a period or a person has nothing to choose from, and its empty place kept
// the head 62 px high.
func TestAnEmptyFilterKeepsNoRoomInTheHead(t *testing.T) {
	for _, rule := range strings.Split(css.RenderGlobalCSS(titleInBar()), "}") {
		if strings.Contains(rule, `[data-opening-head="true"]:not(:has(`) && strings.Contains(rule, "[data-scope]:not(:empty)") && strings.Contains(rule, "min-block-size:0") {
			return
		}
	}
	t.Error("a head without anything in it keeps its height")
}
