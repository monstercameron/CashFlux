// SPDX-License-Identifier: MIT

package checkpoint

import (
	"testing"
	"time"
)

func mk(id string) Checkpoint {
	return Checkpoint{ID: id, At: time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC), Label: "before " + id, Size: 100}
}

func ids(cs []Checkpoint) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.ID
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPush(t *testing.T) {
	cases := []struct {
		name        string
		start       []string
		add         string
		max         int
		wantKept    []string
		wantDropped []string
	}{
		{"empty ring", nil, "a", 3, []string{"a"}, nil},
		{"under cap appends", []string{"a"}, "b", 3, []string{"a", "b"}, nil},
		{"at cap drops oldest", []string{"a", "b", "c"}, "d", 3, []string{"b", "c", "d"}, []string{"a"}},
		{"over cap drops several", []string{"a", "b", "c", "d"}, "e", 2, []string{"d", "e"}, []string{"a", "b", "c"}},
		{"max below one clamps", []string{"a"}, "b", 0, []string{"b"}, []string{"a"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var start []Checkpoint
			for _, id := range tc.start {
				start = append(start, mk(id))
			}
			startLen := len(start)
			kept, dropped := Push(start, mk(tc.add), tc.max)
			if !eq(ids(kept), tc.wantKept) {
				t.Errorf("kept = %v, want %v", ids(kept), tc.wantKept)
			}
			if !eq(ids(dropped), tc.wantDropped) {
				t.Errorf("dropped = %v, want %v", ids(dropped), tc.wantDropped)
			}
			if len(start) != startLen {
				t.Errorf("input mutated: len %d → %d", startLen, len(start))
			}
		})
	}
}

func TestRemoveAndFind(t *testing.T) {
	idx := []Checkpoint{mk("a"), mk("b"), mk("c")}
	out, ok := Remove(idx, "b")
	if !ok || !eq(ids(out), []string{"a", "c"}) {
		t.Fatalf("Remove(b) = %v ok=%v", ids(out), ok)
	}
	if _, ok := Remove(idx, "zz"); ok {
		t.Fatal("Remove of a missing id reported found")
	}
	if len(idx) != 3 {
		t.Fatal("Remove mutated its input")
	}
	if c, ok := Find(idx, "c"); !ok || c.Label != "before c" {
		t.Fatalf("Find(c) = %+v ok=%v", c, ok)
	}
	if _, ok := Find(idx, "zz"); ok {
		t.Fatal("Find of a missing id reported found")
	}
}

func TestIndexRoundTripAndCorruption(t *testing.T) {
	idx := []Checkpoint{mk("a"), mk("b")}
	raw := EncodeIndex(idx)
	back := DecodeIndex(raw)
	if !eq(ids(back), []string{"a", "b"}) {
		t.Fatalf("round trip = %v", ids(back))
	}
	if back[0].Label != "before a" || back[0].Size != 100 || !back[0].At.Equal(idx[0].At) {
		t.Fatalf("fields lost in round trip: %+v", back[0])
	}
	if EncodeIndex(nil) != "" {
		t.Fatal("empty index should encode to empty string")
	}
	if DecodeIndex("") != nil {
		t.Fatal("empty raw should decode to nil")
	}
	if DecodeIndex("{not json]") != nil {
		t.Fatal("corrupt raw should decode to nil, not error state")
	}
}

func TestTheOriginalFromBeforeARepairStays(t *testing.T) {
	index := []Checkpoint{{ID: "original", Repair: "debts"}}
	for _, id := range []string{"a", "b", "c", "d"} {
		index, _ = Push(index, Checkpoint{ID: id}, 2)
	}
	if _, ok := Find(index, "original"); !ok || len(index) != 3 {
		t.Errorf("kept %+v", index)
	}
	index, dropped := Push(index, Checkpoint{ID: "second", Repair: "debts"}, 2)
	if len(index) != 4 || len(dropped) != 0 {
		t.Errorf("another original dropped %+v", dropped)
	}
	if again := DecodeIndex(EncodeIndex(index)); again[0].Repair != "debts" {
		t.Error("forgot what the original is for")
	}
}

func TestSameDay(t *testing.T) {
	ny := time.FixedZone("EST", -5*3600)
	utc := time.UTC
	cases := []struct {
		name string
		a, b time.Time
		want bool
	}{
		{"same utc day", time.Date(2026, 12, 24, 1, 0, 0, 0, utc), time.Date(2026, 12, 24, 23, 59, 0, 0, utc), true},
		{"different utc day", time.Date(2026, 12, 23, 23, 59, 0, 0, utc), time.Date(2026, 12, 24, 0, 1, 0, 0, utc), false},
		{"same local day across utc midnight", time.Date(2026, 12, 24, 2, 0, 0, 0, utc), time.Date(2026, 12, 23, 22, 0, 0, 0, ny), true},
		{"zero time is never same day", time.Time{}, time.Date(2026, 12, 24, 12, 0, 0, 0, utc), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SameDay(tc.a, tc.b); got != tc.want {
				t.Errorf("SameDay(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestConflictCopiesReplaceInPlaceAndNeverPushOutEarlierCopies(t *testing.T) {
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	index := []Checkpoint{
		{ID: "daily-1", At: now, Label: "sync", Size: 100},
		{ID: "bulk-1", At: now, Label: "bulk", Size: 100},
		{ID: "bulk-2", At: now, Label: "bulk", Size: 100},
	}

	for try := 1; try <= 5; try++ {
		cID := "c-" + string(rune('0'+try))
		sID := "s-" + string(rune('0'+try))
		var droppedC, droppedS []Checkpoint
		index, droppedC = Push(index, Checkpoint{ID: cID, At: now, Label: "conflict", Size: 120}, MaxEntries)
		index, droppedS = Push(index, Checkpoint{ID: sID, At: now, Label: "server", Size: 130}, MaxEntries)
		if try == 1 {
			if len(droppedC) != 0 || len(droppedS) != 0 {
				t.Fatalf("try 1 unexpectedly dropped %+v / %+v", droppedC, droppedS)
			}
		} else {
			prevC := "c-" + string(rune('0'+try-1))
			prevS := "s-" + string(rune('0'+try-1))
			if !eq(ids(droppedC), []string{prevC}) || !eq(ids(droppedS), []string{prevS}) {
				t.Fatalf("try %d dropped = (%v, %v), want ([%s], [%s])", try, ids(droppedC), ids(droppedS), prevC, prevS)
			}
		}
		if len(index) != 5 {
			t.Fatalf("try %d len(index) = %d, want 5", try, len(index))
		}
		for _, keep := range []string{"daily-1", "bulk-1", "bulk-2", cID, sID} {
			if _, ok := Find(index, keep); !ok {
				t.Fatalf("try %d missing %s in %v", try, keep, ids(index))
			}
		}
	}
}

func TestConflictCopiesWithDistinctSlotsCoexist(t *testing.T) {
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	var index []Checkpoint
	index, _ = Push(index, Checkpoint{ID: "daily", At: now, Label: "sync", Size: 100}, MaxEntries)
	index, _ = Push(index, Checkpoint{ID: "c1-a", At: now, Label: "conflict", Slot: "conflict:c1", Size: 100}, MaxEntries)
	index, _ = Push(index, Checkpoint{ID: "s1-a", At: now, Label: "server", Slot: "server:c1", Size: 100}, MaxEntries)

	// Retry of c1 replaces only c1 in place.
	var dropped []Checkpoint
	index, dropped = Push(index, Checkpoint{ID: "c1-b", At: now, Label: "conflict", Slot: "conflict:c1", Size: 100}, MaxEntries)
	if !eq(ids(dropped), []string{"c1-a"}) {
		t.Fatalf("retry dropped = %v, want [c1-a]", ids(dropped))
	}
	index, dropped = Push(index, Checkpoint{ID: "s1-b", At: now, Label: "server", Slot: "server:c1", Size: 100}, MaxEntries)
	if !eq(ids(dropped), []string{"s1-a"}) {
		t.Fatalf("retry dropped = %v, want [s1-a]", ids(dropped))
	}

	// A second conflict c2 keeps c1 and daily intact (total 5).
	index, dropped = Push(index, Checkpoint{ID: "c2", At: now, Label: "conflict", Slot: "conflict:c2", Size: 100}, MaxEntries)
	if len(dropped) != 0 {
		t.Fatalf("distinct conflict c2 dropped = %v, want none", ids(dropped))
	}
	index, dropped = Push(index, Checkpoint{ID: "s2", At: now, Label: "server", Slot: "server:c2", Size: 100}, MaxEntries)
	if len(dropped) != 0 {
		t.Fatalf("distinct conflict s2 dropped = %v, want none", ids(dropped))
	}
	if !eq(ids(index), []string{"daily", "c1-b", "s1-b", "c2", "s2"}) {
		t.Fatalf("kept = %v, want [daily c1-b s1-b c2 s2]", ids(index))
	}
}

func TestThirdConflictDoesNotEvictEarlierSafetyCopy(t *testing.T) {
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	var index []Checkpoint
	index, _ = Push(index, Checkpoint{ID: "replaced-1", At: now, Label: "replaced", Size: 100}, MaxEntries)

	for i := range 6 {
		slotC := "conflict:c" + string(rune('0'+i))
		slotS := "server:c" + string(rune('0'+i))
		index, _ = Push(index, Checkpoint{ID: slotC, At: now.Add(time.Duration(i+1) * time.Minute), Label: "conflict", Slot: slotC, Size: 100}, MaxEntries)
		index, _ = Push(index, Checkpoint{ID: slotS, At: now.Add(time.Duration(i+1) * time.Minute), Label: "server", Slot: slotS, Size: 100}, MaxEntries)
	}

	if _, ok := Find(index, "replaced-1"); !ok {
		t.Fatalf("earlier replaced safety copy was evicted after 6 conflicts: kept=%v", ids(index))
	}
	if len(index) != MaxEntries {
		t.Fatalf("len(index) = %d, want %d (kept=%v)", len(index), MaxEntries, ids(index))
	}
}
