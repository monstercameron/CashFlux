// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/store"
)

func edit(id string, value int) store.RecordChange {
	return store.RecordChange{Table: "transactions", ID: id, After: json.RawMessage(fmt.Sprint(value))}
}

func unsentIDs(u Unsent) string {
	s := ""
	for _, b := range u.Batches {
		s += b.ID
		if b.Whole {
			s += "*"
		}
		s += " "
	}
	return s
}

func TestUnsentKeepsEverySaveUntilItIsMoved(t *testing.T) {
	u := Unsent{}.With("a", []store.RecordChange{edit("r", 1)}, false, false).With("b", []store.RecordChange{edit("r", 2)}, false, false)
	u = u.With("nothing", nil, false, false)
	if u = ReadUnsent(u.String()); unsentIDs(u) != "a b " || string(u.Batches[1].Changes[0].After) != "2" {
		t.Fatalf("read back as %+v", u)
	}
	// "c" is saved while "a" and "b" are moved.
	moved := map[string]bool{"a": true, "b": true}
	left := u.With("c", []store.RecordChange{edit("s", 3)}, false, true).Without(moved)
	if unsentIDs(left) != "c " {
		t.Errorf("left are %q", unsentIDs(left))
	}
	if left = left.Without(map[string]bool{"c": true}); left.String() != "" || len(ReadUnsent("").Batches) != 0 {
		t.Errorf("nothing unsent is %q", left)
	}
}

// The whole household is sent as it is then, but a save after it needs a new id: the one before may be
// in the outbox already.
func TestUnsentWholeHousehold(t *testing.T) {
	u := Unsent{}.With("a", []store.RecordChange{edit("r", 1)}, false, false).With("b", nil, true, false)
	if unsentIDs(u) != "b* " {
		t.Errorf("whole is %q", unsentIDs(u))
	}
	if u = u.With("c", []store.RecordChange{edit("r", 2)}, false, false); unsentIDs(u) != "c* " || len(u.Batches[0].Changes) != 0 {
		t.Errorf("a change after it is %+v", u)
	}
}

func TestUnsentStaysShort(t *testing.T) {
	var u Unsent
	for i := range maxUnsentBatches + 1 {
		u = u.With(fmt.Sprint(i), []store.RecordChange{edit(fmt.Sprint("r", i%3), i)}, false, true)
	}
	if len(u.Batches) != maxUnsentBatches+1 {
		t.Fatalf("%d batches while they are moved", len(u.Batches))
	}
	u = u.With("last", []store.RecordChange{edit("r0", 99)}, false, false)
	if unsentIDs(u) != "last " || len(u.Batches[0].Changes) != 3 || string(u.Batches[0].Changes[0].After) != "99" {
		t.Errorf("put together they are %+v", u)
	}
}

// An entry was added and deleted again. The others may have heard of it before the app was closed, so
// putting the saves together must not leave out that it is deleted.
func TestUnsentThatTookItselfBackIsStillSent(t *testing.T) {
	gone := edit("gone", 1)
	u := Unsent{}.With("add", []store.RecordChange{gone}, false, false)
	for i := range maxUnsentBatches - 1 {
		u = u.With(fmt.Sprint(i), []store.RecordChange{edit("r", i)}, false, false)
	}
	u = u.With("delete", []store.RecordChange{{Table: gone.Table, ID: gone.ID, Before: gone.After}}, false, false)
	if unsentIDs(u) != "delete-there delete " {
		t.Fatalf("put together they are %q", unsentIDs(u))
	}
	var outbox []OutboxEntry
	for _, b := range ReadUnsent(u.String()).Batches {
		outbox = EnqueueOutbox(outbox, OutboxEntry{ChangeID: b.ID, Kind: BatchKindRecords, Changes: b.Changes})
	}
	last := map[string]string{}
	for _, entry := range outbox {
		for _, c := range entry.Changes {
			last[c.ID] = string(c.After)
		}
	}
	if after, sent := last["gone"]; !sent || after != "" || last["r"] != fmt.Sprint(maxUnsentBatches-2) {
		t.Errorf("the others end with %q (sent %v) and %q", after, sent, last["r"])
	}
}

func TestUnsentThatCannotBeReadSendsEverything(t *testing.T) {
	for _, raw := range []string{"{", "[]", "{}", `{"batches":[{"changes":[{}]}]}`, `{"batches":[{"id":"a"}]}`, `{"batches":[{"id":"a","whole":true,"changes":[{}]}]}`} {
		u := ReadUnsent(raw)
		if len(u.Batches) != 1 || !u.Batches[0].Whole || u.Batches[0].ID == "" || u.Batches[0].ID != ReadUnsent(raw).Batches[0].ID {
			t.Errorf("%s reads as %+v", raw, u)
		}
	}
	bad := Unsent{}.With("a", []store.RecordChange{{Table: "accounts", ID: "x", After: json.RawMessage("{")}}, false, false)
	if u := ReadUnsent(bad.String()); unsentIDs(u) != "a* " {
		t.Errorf("a record that is no JSON is saved as %q", unsentIDs(u))
	}
}
