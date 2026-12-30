// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Beside "Moved $7,616,000.00" a title at 360 px read "Metropolita/n". The words at the edge can take two
// lines, a word of the title cannot.
func TestWordsAtTheEdgeLeaveRoomForTheTitle(t *testing.T) {
	rules := rulesOfRow(t, design.Row{ID: "a", Title: "Metropolitan", Reading: "Moved $7,616,000.00"})
	got := rules(`<li[^>]*data-row="a"[^>]*data-words="true"[^>]*>`, "")
	if !strings.Contains(got, "minmax(var(--name-room,0px),1fr)") || !strings.Contains(got, "--name-room:min(6.5rem,36cqi)") {
		t.Errorf("the title has only these rules: %q", got)
	}
}
