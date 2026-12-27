// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// TestChangeCursorIsNeverRememberedTooLong compares the cursor that the store answers with the one in
// the database after everything that can move it, and after what must not.
func TestChangeCursorIsNeverRememberedTooLong(t *testing.T) {
	s := newStore(t)
	member := func(name string) RecordChange {
		raw, err := json.Marshal(domain.Member{ID: "m1", Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return RecordChange{Table: "members", ID: "m1", After: raw}
	}
	roll := func(statement string) func() error {
		return func() error {
			tx, err := s.db.Begin()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
			// Somebody asks inside the transaction, where the cursor has moved for the moment.
			if _, err := changeCursor(t.Context(), tx); err != nil {
				return err
			}
			return tx.Rollback()
		}
	}
	steps := []struct {
		name  string
		moves bool
		do    func() error
	}{
		{"nothing", false, func() error { return nil }},
		{"add", true, func() error { return s.PutMember(domain.Member{ID: "m1", Name: "Ada"}) }},
		{"the same again", false, func() error { return s.PutMember(domain.Member{ID: "m1", Name: "Ada"}) }},
		{"edit", true, func() error { return s.PutMember(domain.Member{ID: "m1", Name: "Bo"}) }},
		{"an edit rolled back", false, roll(`UPDATE members SET data='{"id":"m1","name":"Never"}'`)},
		{"a removal rolled back", false, roll(`DELETE FROM members`)},
		{"a statement that fails", false, func() error {
			if _, err := s.db.Exec(`INSERT INTO members(id,data) VALUES('m2','{}'),('m1','{}')`); err == nil {
				return errors.New("a second m1 was accepted")
			}
			return nil
		}},
		{"a value", true, func() error { return s.SetKV("k", "v") }},
		{"an undo", true, func() error {
			return s.ReplayChanges([]RecordChange{member("Ada")})
		}},
		{"a commit that came too late", false, func() error {
			if _, err := s.CommitAt(t.Context(), 0, []RecordChange{member("Cy")}); !errors.Is(err, ErrStaleCommit) {
				return errors.New("a stale commit was accepted")
			}
			return nil
		}},
		{"forgetting old changes", false, func() error {
			at, err := s.ChangeCursor()
			if err != nil {
				return err
			}
			return s.PruneChanges(at)
		}},
		{"a removal", true, func() error { _, err := s.DeleteMember("m1"); return err }},
		{"another household", true, func() error { return s.Load(SampleDataset()) }},
		{"wiping", true, s.Wipe},
	}
	last, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range steps {
		if err := step.do(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		want, err := changeCursor(t.Context(), s.db)
		if err != nil {
			t.Fatal(err)
		}
		for _, ask := range []string{"first", "second"} { // the second answer is the remembered one
			if got, err := s.ChangeCursor(); err != nil || got != want {
				t.Fatalf("%s, %s answer: %d (%v), want %d", step.name, ask, got, err, want)
			}
		}
		if _, got, err := s.ListRecords(t.Context(), "members"); err != nil || got != want {
			t.Fatalf("%s: records say %d (%v), want %d", step.name, got, err, want)
		}
		if (want != last) != step.moves {
			t.Fatalf("%s: the cursor went from %d to %d", step.name, last, want)
		}
		last = want
	}
}

// TestListMembersIsNeverOld changes the members in every way the app does and compares what the store
// answers with what is in the table.
func TestListMembersIsNeverOld(t *testing.T) {
	s := newStore(t)
	check := func(after string) {
		t.Helper()
		want, err := loadRows[domain.Member](s.db, "members")
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			got, err := s.ListMembers()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("after %s: %+v, want %+v", after, got, want)
			}
		}
	}
	check("nothing")
	custom := map[string]any{"tags": []any{"a", "b"}, "n": 3.5}
	if err := s.PutMember(domain.Member{ID: "m1", Name: "Ada", Role: domain.RoleOwner, Custom: custom}); err != nil {
		t.Fatal(err)
	}
	check("adding")

	// What a caller does with the answer stays with the caller.
	mine, err := s.ListMembers()
	if err != nil {
		t.Fatal(err)
	}
	mine[0].Name, mine[0].Role = "Changed", domain.RoleViewer
	mine[0].Custom["tags"].([]any)[0] = "changed"
	mine[0].Custom["new"] = true
	check("a caller changed its copy")

	if err := s.PutMember(domain.Member{ID: "m1", Name: "Ada", Role: domain.RoleViewer}); err != nil {
		t.Fatal(err)
	}
	check("another role")

	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("DELETE FROM members"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	check("a failed save")

	base, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	before, _, err := s.GetRecord(t.Context(), "members", "m1")
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(domain.Member{ID: "m1", Name: "Ada", Role: domain.RoleAdmin})
	if _, err := s.CommitAt(t.Context(), base, []RecordChange{{Table: "members", ID: "m1", Before: before.Data, After: after}}); err != nil {
		t.Fatal(err)
	}
	check("a command")
	if err := s.ReplayChangesExpected([]RecordChange{{Table: "members", ID: "m1", Before: after, After: before.Data}}); err != nil {
		t.Fatal(err)
	}
	check("an undo")
	if err := s.Load(SampleDataset()); err != nil {
		t.Fatal(err)
	}
	check("a restore")
	if err := s.Wipe(); err != nil {
		t.Fatal(err)
	}
	check("wiping")
}

// TestReadingWhileOthersWrite reads and writes from several goroutines. Records and their cursor have to
// belong together: every write adds one record and moves the cursor by one.
func TestReadingWhileOthersWrite(t *testing.T) {
	s := newStore(t)
	start, err := s.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	for writer := range 4 {
		all.Go(func() {
			for i := range 25 {
				if err := s.SetKV(string(rune('a'+writer))+string(rune('a'+i)), "v"); err != nil {
					t.Error(err)
				}
			}
		})
		all.Go(func() {
			for range 50 {
				rows, at, err := s.ListRecords(context.Background(), "appkv")
				if err != nil || uint64(len(rows)) != at-start {
					t.Errorf("%d records at %d (%v), began at %d", len(rows), at, err, start)
				}
			}
		})
	}
	all.Wait()
}

func TestReadingAClosedStoreFails(t *testing.T) {
	s, err := NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListMembers(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeCursor(); err == nil {
		t.Error("a closed store said where it is")
	}
	if _, err := s.ListMembers(); err == nil {
		t.Error("a closed store listed members")
	}
}
