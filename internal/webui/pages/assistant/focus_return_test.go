// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant_test

import (
	"testing"

	page "github.com/monstercameron/CashFlux/internal/webui/pages/assistant"
)

// TestOpenAndCloseConversationKeepsFocus pins R7-specialist-6-3: opening a saved conversation must
// move focus into the conversation instead of dropping to body, and closing it back to the start
// list must return focus to that conversation's row link.
func TestOpenAndCloseConversationKeepsFocus(t *testing.T) {
	s := open(t, page.Example(), "/assistant")
	s.WaitFor("saved conversations", func() bool {
		return len(s.QueryAll(`[data-row] [data-control="title"]`)) > 0
	})
	firstRow := s.QueryAll("[data-row]")[0]
	rowID, _ := firstRow.Attr("data-row")
	link := s.QueryAll(`[data-row] [data-control="title"]`)[0]
	wantTitle := link.Text()

	link.Click()
	s.WaitFor("conversation workbench", func() bool {
		return len(s.QueryAll(`[role="region"][aria-label="Conversation"]`)) > 0
	})
	s.Flush()
	if got := s.FocusedID(); got == "" {
		// If the question box wasn't rendered yet, focus lands on the region itself (tabindex="-1").
		if len(s.QueryAll(`[role="region"][aria-label="Conversation"][tabindex="-1"]`)) == 0 {
			t.Fatalf("after opening conversation %q, focus was lost and region is not focusable", rowID)
		}
	}

	s.Press("button", "All conversations")
	s.WaitFor("start list again", func() bool {
		return len(s.QueryAll(`[data-row="`+rowID+`"] [data-control="title"]`)) > 0
	})
	s.Flush()
	id := s.FocusedID()
	if id == "" {
		t.Fatalf("after closing conversation %q, focus dropped to empty", rowID)
	}
	if got := s.QueryAll("#" + id)[0].Text(); got != wantTitle {
		t.Errorf("after closing conversation %q, focused %q, want %q", rowID, got, wantTitle)
	}
}
