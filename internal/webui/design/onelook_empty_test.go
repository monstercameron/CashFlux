// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/css"
)

// Under tabs, as on Planning and Rules, what an empty page says stood 64 px lower than an answer.
func TestAnEmptyPageUnderTabsBeginsWhereAnAnswerDoes(t *testing.T) {
	for _, rule := range strings.Split(css.RenderGlobalCSS(oneLook()), "}") {
		if strings.Contains(rule, `[role="tabpanel"]:not(:has([data-answer], section, article)) [data-align=""][data-layout]`) &&
			strings.Contains(rule, "min-height:0") && strings.Contains(rule, "padding-block:0") {
			return
		}
	}
	t.Error("nothing moves it up")
}
