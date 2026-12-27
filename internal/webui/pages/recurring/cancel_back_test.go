// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
)

// Closing or cancelling a "new" form must replace the history entry instead of pushing a new one:
// Back after a cancel returns to the page before the form (never reopening the empty form),
// Back from an opened (not cancelled) form still closes it, and dirty forms still guard leaving.
func TestCancelNewFormReplacesHistoryAndKeepsBackAndUnsavedGuard(t *testing.T) {
	t.Run("back after cancel does not reopen new form", func(t *testing.T) {
		app := household(t, 2_000_00)
		s := open(t, app, "/recurring")
		s.WaitFor("add button", has(s, "Add bill"))

		s.Press("button", "Add bill")
		s.WaitFor("new form open", has(s, "Which way does it go?"))
		if got := s.Router().Location(rx.Untracked()).RawQuery; got != "open=new" {
			t.Fatalf("after Add bill, query = %q, want open=new", got)
		}

		s.Press("button", "Cancel")
		s.WaitFor("drawer closed after cancel", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
		if got := s.Router().Location(rx.Untracked()).RawQuery; got != "" {
			t.Fatalf("after Cancel, query = %q, want empty", got)
		}

		s.Router().Back()
		s.Flush()
		if got := s.Router().Location(rx.Untracked()).RawQuery; got != "" {
			t.Fatalf("Back after Cancel reopened form: query = %q, want empty", got)
		}
		if len(s.QueryAll(`[role="dialog"]`)) != 0 {
			t.Fatalf("Back after Cancel reopened dialog")
		}
	})

	t.Run("back from opened uncancelled form still closes it", func(t *testing.T) {
		app := household(t, 2_000_00)
		s := open(t, app, "/recurring")
		s.WaitFor("add button", has(s, "Add bill"))

		s.Press("button", "Add bill")
		s.WaitFor("new form open", has(s, "Which way does it go?"))

		s.Router().Back()
		s.Flush()
		s.WaitFor("drawer closed by Back", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
		if got := s.Router().Location(rx.Untracked()).RawQuery; got != "" {
			t.Fatalf("after Back from open form, query = %q, want empty", got)
		}
	})

	t.Run("dirty form still guards unsaved changes on cancel", func(t *testing.T) {
		app := household(t, 2_000_00)
		s := open(t, app, "/recurring")
		s.WaitFor("add button", has(s, "Add bill"))

		s.Press("button", "Add bill")
		s.WaitFor("new form open", has(s, "Which way does it go?"))
		s.Fill("Name", "Water utility")
		s.Flush()

		// Without confirming leave, Cancel / Escape keeps the dirty drawer open via router.GuardDirty.
		s.Press("button", "Cancel")
		time.Sleep(100 * time.Millisecond)
		if len(s.QueryAll(`[role="dialog"]`)) == 0 {
			t.Fatalf("Cancel closed dirty form without guarding unsaved changes")
		}
		s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "Escape"})
		time.Sleep(100 * time.Millisecond)
		if len(s.QueryAll(`[role="dialog"]`)) == 0 {
			t.Fatalf("Escape closed dirty form without guarding unsaved changes")
		}
	})
}
