// SPDX-License-Identifier: MIT

package syncengine

import "testing"

func TestStatusSnapshotReportsArrivedChanges(t *testing.T) {
	_, a, b := two(t)
	a.write("c1", a.put(t, "tx-a1", -100))
	a.write("c2", a.put(t, "tx-a2", -200))
	a.write("c3", a.put(t, "tx-a3", -300))
	syncAll(t, a, b)

	if got := b.engine.Status().Arrived; got != 3 {
		t.Fatalf("after pulling 3 changes, Arrived = %d, want 3", got)
	}
	if err := b.engine.SyncOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := b.engine.Status().Arrived; got != 0 {
		t.Fatalf("after idle sync, Arrived = %d, want 0", got)
	}
}
