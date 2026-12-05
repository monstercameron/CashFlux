// SPDX-License-Identifier: MIT

package dedupe

import "testing"

func TestSurvivorOrdinal219(t *testing.T) {
	ids := []string{"t1", "t2", "t3"}
	if got := SurvivorOrdinal(ids, "t1"); got != 1 {
		t.Fatalf("SurvivorOrdinal(t1) = %d, want 1", got)
	}
	if got := SurvivorOrdinal(ids, "t2"); got != 2 {
		t.Fatalf("SurvivorOrdinal(t2) = %d, want 2", got)
	}
	if got := SurvivorOrdinal(ids, "t3"); got != 3 {
		t.Fatalf("SurvivorOrdinal(t3) = %d, want 3", got)
	}
	if got := SurvivorOrdinal(ids, "missing"); got != 1 {
		t.Fatalf("SurvivorOrdinal(missing) = %d, want 1", got)
	}
}
