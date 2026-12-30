// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"testing"

	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
)

// TestOpenAndCloseTileMakerKeepsFocus pins R7-specialist-6-3 for Studio's tile maker, which shares
// design.Workbench: opening a tile moves focus into Settings/Preview, and returning via "All tiles"
// keeps focus on the page instead of dropping to body.
func TestOpenAndCloseTileMakerKeepsFocus(t *testing.T) {
	s := open(t, page.Example(), "/studio")
	s.WaitFor("tile wall", func() bool {
		return len(s.QueryAll(`a[href*="edit="]`)) > 0
	})
	link := s.QueryAll(`a[href*="edit="]`)[0]
	wantHref, _ := link.Attr("href")

	link.Click()
	s.WaitFor("tile maker", func() bool {
		return len(s.QueryAll(`[role="region"][aria-label="Settings"][tabindex="-1"]`)) > 0
	})
	s.Flush()

	s.Press("button", "All tiles")
	s.WaitFor("tile wall again", func() bool {
		return len(s.QueryAll(`a[href="`+wantHref+`"]`)) > 0
	})
	s.Flush()
	if got := s.FocusedID(); got == "" {
		t.Fatalf("after closing tile maker, focus dropped to empty")
	}
}
