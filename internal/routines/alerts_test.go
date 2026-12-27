// SPDX-License-Identifier: MIT

package routines

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func TestAlertSelfCommandsDoNotRetriggerCheck(t *testing.T) {
	for _, cmd := range []string{
		commandCheck,
		"notifications.visit",
		"notifications.set-read",
		"notifications.snooze",
		"notifications.wake",
		"notifications.dismiss",
		"notifications.dismiss-all",
		"notifications.restore",
		"notifications.clear-history",
	} {
		r := New(Options{})
		r.Committed(t.Context(), kernel.Receipt{Command: cmd, Changes: []kernel.Change{{Table: "appkv", ID: "k"}}})
		if r.wanted != (wanted{}) {
			t.Errorf("command %q scheduled %+v, want zero", cmd, r.wanted)
		}
	}
	r := New(Options{})
	r.Committed(t.Context(), kernel.Receipt{Command: "transactions.add", Changes: []kernel.Change{{Table: kernel.Transactions.Table(), ID: "t1"}}})
	if !r.wanted.alerts {
		t.Errorf("transactions.add did not schedule alerts check: %+v", r.wanted)
	}
}

func TestUndoRedoAndWholeKernelCommitsCancelPendingRoutines(t *testing.T) {
	for name, receipt := range map[string]kernel.Receipt{
		"undo":       {Command: "transactions.add", Reverses: true, Changes: []kernel.Change{{Table: kernel.Transactions.Table(), ID: "t1"}}},
		"undo whole": {Command: "setup.startOwn", Reverses: true, Whole: true, Changes: []kernel.Change{{Table: kernel.Accounts.Table(), ID: "a1"}}},
		"whole":      {Command: "setup.startOwn", Whole: true, Changes: []kernel.Change{{Table: kernel.Accounts.Table(), ID: "a1"}}},
	} {
		t.Run(name, func(t *testing.T) {
			r := New(Options{})
			r.Committed(t.Context(), kernel.Receipt{Command: "transactions.add", Changes: []kernel.Change{{Table: kernel.Transactions.Table(), ID: "t1"}}})
			if !r.wanted.alerts {
				t.Fatal("expected ordinary commit to mark alerts wanted")
			}
			genBefore := r.planGen
			r.Committed(t.Context(), receipt)
			if r.wanted != (wanted{}) || r.planned || r.planGen == genBefore {
				t.Errorf("%s left pending work: wanted=%+v planned=%v gen=%d->%d", name, r.wanted, r.planned, genBefore, r.planGen)
			}
		})
	}
	// Device lifecycle whole events (restore/follow) still trigger routines.
	r := New(Options{})
	r.Committed(t.Context(), kernel.Receipt{Command: "device.follow", Whole: true, Changes: []kernel.Change{{Table: kernel.Accounts.Table(), ID: "a1"}}})
	if !r.wanted.all || !r.wanted.alerts {
		t.Errorf("device.follow did not schedule routines: %+v", r.wanted)
	}
}
