// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

func TestEditFromRecordReturnsToRecordAndBackLeavesCleanly(t *testing.T) {
	t.Run("edit cancel returns to record", func(t *testing.T) {
		app := household(t, 2_380_00, bills()...)
		s := open(t, app, "/recurring")
		s.WaitFor("power row", has(s, "City Power"))

		s.Press("link", "City Power")
		s.WaitFor("record drawer open", has(s, "City Power is $96 every month."))
		s.Press("button", "Edit")
		s.WaitFor("edit drawer open", has(s, "Edit bill", "Save changes"))

		s.Press("button", "Cancel")
		s.WaitFor("returned to record drawer", has(s, "City Power is $96 every month."))
		if q := s.Router().Location(rx.Untracked()).RawQuery; q != "due=2026-03-14&open=power" {
			t.Fatalf("after Cancel, query = %q, want due=2026-03-14&open=power", q)
		}

		s.Router().Back()
		s.Flush()
		s.WaitFor("back closes drawer cleanly", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
		if q := s.Router().Location(rx.Untracked()).RawQuery; q != "" {
			t.Fatalf("after Back, query = %q, want empty", q)
		}
	})

	t.Run("edit save returns to record", func(t *testing.T) {
		app := household(t, 2_380_00, bills()...)
		s := open(t, app, "/recurring")
		s.WaitFor("power row", has(s, "City Power"))

		s.Press("link", "City Power")
		s.WaitFor("record drawer open", has(s, "City Power is $96 every month."))
		s.Press("button", "Edit")
		s.WaitFor("edit drawer open", has(s, "Edit bill", "Save changes"))

		s.Fill("Name", "City Power & Light")
		s.Press("button", "Save changes")
		s.WaitFor("returned to updated record drawer", has(s, "City Power & Light is $96 every month."))
		if q := s.Router().Location(rx.Untracked()).RawQuery; q != "due=2026-03-14&open=power" {
			t.Fatalf("after Save, query = %q, want due=2026-03-14&open=power", q)
		}

		s.Router().Back()
		s.Flush()
		s.WaitFor("back closes drawer cleanly", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	})

	t.Run("record payment from record returns to record", func(t *testing.T) {
		app := household(t, 2_380_00, bills()...)
		s := open(t, app, "/recurring")
		s.WaitFor("power row", has(s, "City Power"))

		s.Press("link", "City Power")
		s.WaitFor("record drawer open", has(s, "City Power is $96 every month."))
		fromMenu(s, "Record payment")
		s.WaitFor("pay form open", has(s, "$96 was expected, due Mar 14."))

		s.PressInDrawer("Record payment")
		s.WaitFor("returned to record drawer", has(s, "City Power is $96 every month."))
		if q := s.Router().Location(rx.Untracked()).RawQuery; q != "due=2026-03-14&open=power" {
			t.Fatalf("after Record payment, query = %q, want due=2026-03-14&open=power", q)
		}

		s.Router().Back()
		s.Flush()
		s.WaitFor("back closes drawer cleanly", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	})

	t.Run("delete from edit closes drawer instead of showing gone", func(t *testing.T) {
		app := household(t, 2_380_00, bills()...)
		s := open(t, app, "/recurring")
		s.WaitFor("power row", has(s, "City Power"))

		s.Press("link", "City Power")
		s.WaitFor("record drawer open", has(s, "City Power is $96 every month."))
		s.Press("button", "Edit")
		s.WaitFor("edit drawer open", has(s, "Edit bill", "Save changes"))

		s.PressInDrawer("Delete")
		s.WaitFor("drawer closed after delete", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	})
}
