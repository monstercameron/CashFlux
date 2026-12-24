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
