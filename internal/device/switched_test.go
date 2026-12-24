// SPDX-License-Identifier: MIT

package device_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/device"
)

func TestSwitchedNoticeShownOnce(t *testing.T) {
	ctx, f := t.Context(), home(t)
	if f.SwitchedDue(ctx, false, time.Time{}) {
		t.Fatal("a new household should not see the switch notice")
	}
	if !f.SwitchedDue(ctx, true, time.Time{}) {
		t.Fatal("an earlier household should see the switch notice")
	}
	at := time.Date(2026, time.December, 22, 10, 0, 0, 0, time.UTC)
	if !f.SwitchedDue(ctx, false, at) {
		t.Fatal("a household with a copy from before the switch should see the switch notice")
	}
	ok(t, f.MarkSwitchedSeen(ctx))
	if f.SwitchedDue(ctx, true, at) {
		t.Fatal("the switch notice must not show again after it was dismissed")
	}
	f.drawer.fails = device.ErrNoRoom
	refused(t, f.MarkSwitchedSeen(ctx), ": settings.problem.noRoom")
}
