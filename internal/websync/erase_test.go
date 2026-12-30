// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// asked are two devices that changed the same account, so that the second one waits for an answer.
func asked(t *testing.T) *realDeviceRig {
	t.Helper()
	one, two := syncedWith(t, newRealSyncServer(t, true), realPasscode)
	record(t, one, "acc-one", "Kitchen money")
	record(t, two, "acc-one", "Holiday money")
	syncs(t, one)
	if err := two.syncer.SyncNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, two); st.State != settings.SyncConflict {
		t.Fatalf("%q, want a question", st.State)
	}
	if len(two.kept("Kitchen money")) == 0 {
		t.Fatal("the question is not on the device in the first place")
	}
	return two
}

// kept are the names on the disk whose value has what.
func (r *realDeviceRig) kept(what string) []string {
	r.box.mu.Lock()
	defer r.box.mu.Unlock()
	var out []string
	for name, value := range r.box.values {
		if strings.Contains(value, what) {
			out = append(out, name)
		}
	}
	return out
}

// TestAQuestionGoesWithSync: the household stays when sync ends, and the copy of the other side does not.
func TestAQuestionGoesWithSync(t *testing.T) {
	for name, leave := range map[string]func(*realDeviceRig) error{
		"sign out": func(rig *realDeviceRig) error { _, err := rig.syncer.SignOut(t.Context()); return err },
		"stop":     func(rig *realDeviceRig) error { return rig.syncer.StopSync(t.Context()) },
	} {
		t.Run(name, func(t *testing.T) {
			rig := asked(t)
			if err := leave(rig); err != nil {
				t.Fatal(err)
			}
			if left := rig.kept("Kitchen money"); len(left) > 0 {
				t.Errorf("the other side is still in %q", left)
			}
			if len(rig.kept("Holiday money")) == 0 {
				t.Error("the household is gone")
			}
		})
	}
}

// TestEraseTakesWhatSyncKept: nothing of sync is left, not even which household it was.
func TestEraseTakesWhatSyncKept(t *testing.T) {
	rig := asked(t)
	if _, err := rig.dev.Erase(t.Context(), statusOf(t, rig).Household); err != nil {
		t.Fatal(err)
	}
	for _, what := range []string{"Kitchen money", "Holiday money"} {
		if left := rig.kept(what); len(left) > 0 {
			t.Errorf("%q is still in %q", what, left)
		}
	}
	rig.box.mu.Lock()
	defer rig.box.mu.Unlock()
	for name, value := range rig.box.values {
		if strings.HasPrefix(name, "cashflux:websync-") {
			t.Errorf("%s is left: %.60s", name, value)
		}
	}
}
