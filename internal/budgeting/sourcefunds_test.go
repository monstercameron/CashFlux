// SPDX-License-Identifier: MIT

package budgeting

import "testing"

// A budget with a non-positive limit fails validation, so a move must always
// leave at least one minor unit behind.
func TestSourceFundsOfKeepsTheSourceValid(t *testing.T) {
	got := SourceFundsOf(usd(10000), usd(10000), usd(0))
	if got.Movable.Amount != 9999 {
		t.Errorf("Movable = %d, want 9999 — a cent must stay so the limit remains positive", got.Movable.Amount)
	}
}

// An already-overspent source has nothing to give, and must not report a
// negative as if it were an amount.
func TestSourceFundsOfOverspentSourceGivesNothing(t *testing.T) {
	got := SourceFundsOf(usd(10000), usd(-2500), usd(0))
	if got.Movable.Amount != 0 || got.Free.Amount != 0 {
		t.Errorf("movable/free = %d/%d, want 0/0 for an overspent source", got.Movable.Amount, got.Free.Amount)
	}
	if got.CanGive() {
		t.Error("CanGive = true for an overspent source")
	}
}

// Committed can never exceed what is movable — the split has to add up, or the
// caption would claim more is spoken for than exists.
func TestSourceFundsOfClampsCommitted(t *testing.T) {
	got := SourceFundsOf(usd(10000), usd(3000), usd(9999))
	if got.Committed.Amount != got.Movable.Amount {
		t.Errorf("Committed = %d, want it clamped to Movable %d", got.Committed.Amount, got.Movable.Amount)
	}
	if got.Free.Amount != 0 {
		t.Errorf("Free = %d, want 0", got.Free.Amount)
	}
	if got.Committed.Amount+got.Free.Amount != got.Movable.Amount {
		t.Error("committed + free must equal movable")
	}
}
