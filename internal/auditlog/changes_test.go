// SPDX-License-Identifier: MIT

package auditlog_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
)

func TestChangesNameTheirTableOnce(t *testing.T) {
	changes := auditlog.Changes{
		{Table: "transactions", ID: "1", After: "x"}, {Table: "transactions", ID: "2", After: "y"},
		{Table: "accounts", ID: "3", Before: "z", Record: json.RawMessage(`{"id":"3"}`)}, {Table: "transactions", ID: "4", After: "w"},
	}
	raw, err := json.Marshal(auditlog.Entry{Changes: changes})
	if err != nil || strings.Count(string(raw), "transactions") != 2 {
		t.Fatalf("stored as %s: %v", raw, err)
	}
	var back auditlog.Entry
	if err := json.Unmarshal(raw, &back); err != nil || !reflect.DeepEqual(back.Changes, changes) {
		t.Errorf("read back %+v: %v", back.Changes, err)
	}
	if err := json.Unmarshal([]byte(`{"Changes":7}`), &back); err == nil {
		t.Error("changes that cannot be read were accepted")
	}
	if !changes[0].Added() || changes[0].Removed() || changes[2].Added() || !changes[2].Removed() {
		t.Error("added and removed are confused")
	}
}

func TestWithoutValuesKeepsWhatChanged(t *testing.T) {
	entry := auditlog.Entry{ID: "e", Changes: auditlog.Changes{
		{Table: "accounts", ID: "1", Name: "Checking", Before: "x", After: "y", Fields: []auditlog.FieldValues{
			{Key: "name", Before: json.RawMessage(`"Old"`), After: json.RawMessage(`"Checking"`)}}},
		{Table: "accounts", ID: "2", Name: "Savings", Before: "z", Record: json.RawMessage(`{"id":"2"}`)},
	}}
	short := entry.WithoutValues()
	raw, err := json.Marshal(short)
	if err != nil || strings.Contains(string(raw), "Old") || strings.Contains(string(raw), `"id"`) || !short.Dropped {
		t.Errorf("still has values: %s, %v", raw, err)
	}
	if short.Changes[0].Fields[0].Key != "name" || short.Changes[1].Name != "Savings" || short.Changes[0].Before != "x" {
		t.Errorf("lost what changed: %+v", short)
	}
	if entry.Changes[0].Fields[0].Before == nil || entry.Changes[1].Record == nil || entry.Dropped {
		t.Error("the entry itself was changed")
	}
}

func TestTrailFollowsUndoAndPutBack(t *testing.T) {
	undo := func(id string, minute int, action string, ids ...string) auditlog.Entry {
		return auditlog.Entry{ID: id, At: t0.Add(time.Duration(minute) * time.Minute), Action: action, Undoes: ids}
	}
	entries := []auditlog.Entry{
		{ID: "a", At: t0, Action: "added"}, {ID: "b", At: t0.Add(time.Second), Action: "updated"},
		undo("u1", 1, auditlog.ActionUndone, "a", "b"),
	}
	check := func(step, standing string, undone bool) {
		t.Helper()
		trail := auditlog.NewTrail(entries)
		for _, id := range []string{"a", "b"} {
			if got, is := trail.Standing(id); got.ID != standing || is != undone {
				t.Errorf("%s: %s stands as %q, undone %v; want %q, %v", step, id, got.ID, is, standing, undone)
			}
		}
	}
	check("undone", "u1", true)
	entries = append(entries, undo("p1", 2, auditlog.ActionRedone, "u1"))
	check("put back", "p1", false)
	entries = append(entries, undo("u2", 3, auditlog.ActionUndone, "p1"))
	check("undone again", "u2", true)
	if undone := auditlog.Undone(entries); len(undone) != 3 || undone["a"].ID != "u2" || undone["p1"].ID != "u2" {
		t.Errorf("undone are %v", undone)
	}
	trail := auditlog.NewTrail(entries)
	for id, want := range map[string]bool{"a": false, "u1": false, "p1": false, "u2": false} {
		if e, ok := trail.Entry(id); !ok || trail.InForce(e) != want {
			t.Errorf("%s in force is %v", id, !want)
		}
	}
	if by, ok := trail.UndoneBy("a"); !ok || by.ID != "u1" {
		t.Errorf("a was undone by %q", by.ID)
	}
	// Another device undid a alone, later and without knowing.
	entries = append(entries, undo("other", 9, auditlog.ActionUndone, "a"))
	if by, _ := auditlog.NewTrail(entries).UndoneBy("a"); by.ID != "u1" {
		t.Errorf("a was undone by %q", by.ID)
	}
	if got, undone := auditlog.NewTrail(nil).Standing("gone"); got.ID != "gone" || undone {
		t.Errorf("an unknown change stands as %+v, %v", got, undone)
	}
}

func TestOrderAndIDsAreTheSameOnEveryDevice(t *testing.T) {
	a, b := auditlog.Entry{ID: "a", At: t0}, auditlog.Entry{ID: "b", At: t0.In(time.FixedZone("x", 3600))}
	if a.Later(b) || !b.Later(a) || !(auditlog.Entry{ID: "0", At: t0.Add(1)}).Later(b) {
		t.Error("the order depends on more than time and id")
	}
	one, two := auditlog.UndoID(auditlog.ActionUndone, "x", "y"), auditlog.UndoID(auditlog.ActionUndone, "y", "x")
	if one != two || len(one) != 32 || one == auditlog.UndoID(auditlog.ActionRedone, "x", "y") || one == auditlog.UndoID(auditlog.ActionUndone, "x") {
		t.Errorf("ids %s and %s", one, two)
	}
}
