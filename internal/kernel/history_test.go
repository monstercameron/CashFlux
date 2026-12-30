// SPDX-License-Identifier: MIT

package kernel_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// entries returns the history, newest first.
func entries(t *testing.T, f *kerneltest.Fixture) []auditlog.Entry {
	t.Helper()
	all := kerneltest.All(t, f, kernel.History)
	auditlog.Sort(all)
	return all
}

func do(t *testing.T, f *kerneltest.Fixture, cmd kernel.Command) kernel.Receipt {
	t.Helper()
	receipt, err := f.Do(t.Context(), cmd)
	if err != nil {
		t.Fatalf("%s: %v", cmd.Name, err)
	}
	return receipt
}

func remove(name, id string) kernel.Command {
	return kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Categories, id)
		return err
	}}
}

func yes(*kernel.Tx, kernel.Reversal) error { return nil }

func reversal(t *testing.T, f *kerneltest.Fixture, id string) kernel.Reversal {
	t.Helper()
	got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Reversal, error) {
		return kernel.ReversalOf(r, f.Now(), id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func ids(list []auditlog.Entry) []string {
	var out []string
	for _, e := range list {
		out = append(out, e.ID)
	}
	return out
}

func problem(err error) string {
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) {
		return invalid.Problems[0].Code
	}
	return fmt.Sprint(err)
}

func TestEveryCommandHasOneEntry(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "member-owner", Name: "Robin"})
	added := do(t, f, put("test.add", category("a", "Food"), category("b", "Fun")))
	do(t, f, rename("a", func(string) string { return "Groceries" }))
	gone, err := f.Do(kernel.Through(t.Context(), kernel.Cause{Kind: kernel.CauseRule, ID: "rule-1"}), remove("test.remove", "b"))
	if err != nil {
		t.Fatal(err)
	}
	do(t, f, put("test.same", category("a", "Groceries"))) // changes nothing

	got := entries(t, f)
	if len(got) != 3 || got[0].ID != gone.EntryID || got[2].ID != added.EntryID {
		t.Fatalf("%d entries, newest %+v", len(got), got[0])
	}
	first := got[2]
	if first.Command != "test.add" || first.Action != "added" || first.EntityType != "category" || first.EntityID != "a" || first.Summary != "Food" ||
		first.MemberID != "member-owner" || first.MemberName != "Robin" || kernel.AccessOf(first, f.Actor()) != kernel.EditRecords || !first.At.Equal(f.Now()) {
		t.Errorf("the first entry is %+v", first)
	}
	if c := first.Changes; len(c) != 2 || c[1].ID != "b" || c[1].Name != "Fun" || !c[1].Added() || len(c[1].Fields) != 0 || c[1].Record != nil {
		t.Errorf("adding recorded %+v, want an id, a name and a check", c)
	}
	if c := got[1].Changes; len(c) != 1 || len(c[0].Fields) != 1 || c[0].Fields[0].Key != "name" || string(c[0].Fields[0].Before) != `"Food"` || string(c[0].Fields[0].After) != `"Groceries"` {
		t.Errorf("changing recorded %+v", c)
	}
	if c := got[0].Changes; len(c) != 1 || !c[0].Removed() || !strings.Contains(string(c[0].Record), "Fun") || got[0].Cause != "rule" || got[0].CauseID != "rule-1" {
		t.Errorf("removing recorded %+v", got[0])
	}
	if !got[0].Later(got[1]) || !got[1].Later(got[2]) {
		t.Error("commands of the same instant are not in the order they ran")
	}
}

// A member's own view is not in the history, whatever access the command needed (#597).
func TestViewsAreNotInTheHistory(t *testing.T) {
	f := kerneltest.New(t)
	folded := do(t, f, kernel.Command{Name: "test.fold", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, "cashflux:accounts-grouping", "bank")
	}})
	if folded.EntryID != "" || len(entries(t, f)) != 0 {
		t.Errorf("folding made entry %q", folded.EntryID)
	}
	own := do(t, f, kernel.Command{Name: "test.todo", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		return errors.Join(
			kernel.Put(tx, kernel.Tasks, domain.Task{ID: "t", Title: "Call the bank"}),
			kernel.SetValue(tx, kernel.SettingValues, "cashflux:accounts-grouping", "type"),
			kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", `{"theme":"dark"}`),
		)
	}})
	if got := entries(t, f); own.EntryID == "" || len(got) != 1 || len(got[0].Changes) != 1 || got[0].Summary != "Call the bank" {
		t.Errorf("a member's own to-do recorded %+v", got)
	}
	if undone, err := f.Undo(t.Context(), folded); err == nil || undone.Changed() {
		t.Errorf("folding was undone although it changed since: %+v, %v", undone, err)
	}
	if _, err := f.Undo(t.Context(), own); err != nil {
		t.Error(err)
	}
}

// The entry and the change are one commit, and starting over keeps the id (#595).
func TestEntryAndChangeAreOneCommit(t *testing.T) {
	f := kerneltest.New(t)
	f.Store.FailCommits(errors.New("the disk is full"))
	if _, err := f.Do(t.Context(), put("test.add", category("a", "A"))); err == nil || len(entries(t, f)) != 0 || len(f.Store.Dump()) != 0 {
		t.Fatalf("a failed commit left something behind: %v", err)
	}
	f.Store.FailCommits(nil)
	f.Store.BeforeCommit(func() { f.Store.Write(t, "categories", "other", category("other", "Other")) })
	receipt := do(t, f, put("test.add", category("a", "A")))
	if got := entries(t, f); len(got) != 1 || got[0].ID != receipt.EntryID {
		t.Errorf("starting over left %v, want only %s", ids(got), receipt.EntryID)
	}
}

// An unreadable record may be replaced or removed, and cannot come back.
func TestUnreadableRecordsAreRecordedAsHidden(t *testing.T) {
	f := kerneltest.New(t)
	f.Store.Write(t, "categories", "a", "not a category")
	receipt := do(t, f, remove("test.remove", "a"))
	if got := reversal(t, f, receipt.EntryID); got.Obstacle != kernel.NoValues {
		t.Errorf("got %+v", got)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Errorf("the message can still undo it: %v", err)
	}
	do(t, f, remove("test.remove", "a")) // or the books could not be read
}

func TestReverseTakesBackOneEntry(t *testing.T) {
	f := kerneltest.New(t)
	do(t, f, put("test.add", category("a", "A"), category("b", "B")))
	renamed := do(t, f, rename("a", func(string) string { return "A2" }))
	do(t, f, rename("b", func(string) string { return "B2" }))
	removed := do(t, f, remove("test.remove", "b"))

	undo, err := f.Reverse(t.Context(), renamed.EntryID, yes)
	if err != nil {
		t.Fatal(err)
	}
	if all := kerneltest.All(t, f, kernel.Categories); len(all) != 1 || all[0].Name != "A" {
		t.Fatalf("undoing the first name left %+v", all)
	}
	if got := entries(t, f)[0]; got.ID != undo.EntryID || !got.IsUndo() || !slices.Equal(got.Undoes, []string{renamed.EntryID}) {
		t.Errorf("the undo is recorded as %+v", got)
	}
	if plan := reversal(t, f, renamed.EntryID); !plan.PutsBack || plan.Obstacle != kernel.NoObstacle {
		t.Errorf("it cannot be put back: %+v", plan)
	}
	for _, want := range []string{"A2", "A", "A2"} { // from the same entry, as often as somebody likes
		if _, err := f.Reverse(t.Context(), renamed.EntryID, yes); err != nil {
			t.Fatal(err)
		}
		if all := kerneltest.All(t, f, kernel.Categories); all[0].Name != want {
			t.Fatalf("got %+v, want %s", all, want)
		}
	}
	if _, err := f.Reverse(t.Context(), removed.EntryID, yes); err != nil {
		t.Fatal(err)
	}
	if all := kerneltest.All(t, f, kernel.Categories); len(all) != 2 || all[1].Name != "B2" {
		t.Errorf("the removed one came back as %+v", all)
	}
	if _, err := f.Reverse(t.Context(), "nothing", yes); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("an unknown entry: %v", err)
	}
}

// Later changes to the same records, and those that point to a record that would be gone, go along
// or stand in the way (#594).
func TestReverseTakesAlongWhatHasToGo(t *testing.T) {
	f := kerneltest.New(t)
	parent := do(t, f, put("test.add", category("food", "Food")))
	child := do(t, f, put("test.add", domain.Category{ID: "fruit", Name: "Fruit", ParentID: "food"}))
	other := do(t, f, put("test.add", category("fun", "Fun")))
	last := do(t, f, rename("fruit", strings.ToUpper))

	plan := reversal(t, f, parent.EntryID)
	if want := []string{last.EntryID, child.EntryID, parent.EntryID}; !slices.Equal(ids(plan.Entries), want) || plan.Obstacle != kernel.NoObstacle || len(plan.Changes) != 2 {
		t.Fatalf("the plan is %+v", plan)
	}
	refused := errors.New("shown something else")
	if _, err := f.Reverse(t.Context(), parent.EntryID, func(tx *kernel.Tx, r kernel.Reversal) error {
		now, errNow := kernel.List(tx, kernel.Categories)
		after, errAfter := kernel.List(r.After(), kernel.Categories)
		if err := errors.Join(errNow, errAfter); err != nil || len(now) != 3 || len(after) != 1 || len(r.Entries) != 3 {
			t.Errorf("agree sees %+v and then %+v, %v", now, after, err)
		}
		return refused
	}); !errors.Is(err, refused) || len(kerneltest.All(t, f, kernel.Categories)) != 3 {
		t.Fatalf("it went on without agreement: %v", err)
	}
	if _, err := f.Undo(t.Context(), parent); problem(err) != kernel.ProblemUndo+"inUse" {
		t.Errorf("undoing from the message: %v", err)
	}
	if _, err := f.Reverse(t.Context(), parent.EntryID, yes); err != nil {
		t.Fatal(err)
	}
	if all := kerneltest.All(t, f, kernel.Categories); len(all) != 1 || all[0].ID != "fun" {
		t.Errorf("left %+v", all)
	}
	if plan := reversal(t, f, child.EntryID); !plan.PutsBack || len(plan.Entries) != 1 || len(plan.Changes) != 2 {
		t.Errorf("putting back part of it is %+v", plan)
	}
	if _, err := f.Reverse(t.Context(), child.EntryID, yes); err != nil || len(kerneltest.All(t, f, kernel.Categories)) != 3 {
		t.Errorf("putting back failed: %v", err)
	}
	_ = other
}

// What was removed later goes along too, when something that comes back points to it.
func TestReverseBringsBackWhatItPointsTo(t *testing.T) {
	f := kerneltest.New(t)
	do(t, f, put("test.add", category("food", "Food"), domain.Category{ID: "fruit", Name: "Fruit", ParentID: "food"}))
	fruit := do(t, f, remove("test.remove", "fruit"))
	food := do(t, f, remove("test.remove", "food"))
	plan := reversal(t, f, fruit.EntryID)
	if !slices.Equal(ids(plan.Entries), []string{food.EntryID, fruit.EntryID}) || plan.Obstacle != kernel.NoObstacle {
		t.Fatalf("the plan is %+v", plan)
	}
	if _, err := f.Undo(t.Context(), fruit); problem(err) != kernel.ProblemUndo+"inUse" {
		t.Errorf("undoing from the message: %v", err)
	}
}

// Records that one entry removed come back together, although each points to the other, and also when
// one of them pointed to something that was missing already.
func TestReverseBringsBackWhatOneEntryRemoved(t *testing.T) {
	item, link := domain.Recurring{ID: "gym", Label: "Gym"}, domain.TxnLink{ID: "l", RecurringID: "gym", TxnIDs: []string{"never there"}}
	for _, fromTheMessage := range []bool{true, false} {
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Recurring, item)
		kerneltest.Seed(t, f, kernel.TxnLinks, link)
		before := f.Store.Dump()
		receipt := do(t, f, kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			_, errItem := kernel.Delete(tx, kernel.Recurring, "gym")
			_, errLink := kernel.Delete(tx, kernel.TxnLinks, "l")
			return errors.Join(errItem, errLink)
		}})
		var err error
		if fromTheMessage {
			_, err = f.Undo(t.Context(), receipt)
		} else {
			_, err = f.Reverse(t.Context(), receipt.EntryID, yes)
		}
		if err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("from the message %v: %v, left %v", fromTheMessage, err, f.Store.Dump())
		}
	}
}

// Money that waits for its transfer never comes back without the account it is in.
func TestAWaitingTransferComesBackWithItsAccounts(t *testing.T) {
	seed := func(t *testing.T) *kerneltest.Fixture {
		f := kerneltest.New(t)
		account := domain.Account{ID: "from", Name: "From", Currency: "USD", OpeningBalance: money.New(0, "USD")}
		to := account
		to.ID, to.Name = "to", "To"
		kerneltest.Seed(t, f, kernel.Accounts, account, to)
		arrives := money.New(500, "USD")
		kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "e", FromID: "from", DestinationID: "to", Amount: arrives, Currency: "USD", Arrives: &arrives})
		return f
	}
	delete := func(earmark bool, account string) kernel.Command {
		return kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			var errEarmark, errAccount error
			if earmark {
				_, errEarmark = kernel.Delete(tx, kernel.Earmarks, "e")
			}
			if account != "" {
				_, errAccount = kernel.Delete(tx, kernel.Accounts, account)
			}
			return errors.Join(errEarmark, errAccount)
		}}
	}
	for _, account := range []string{"from", "to"} {
		t.Run(account, func(t *testing.T) {
			f := seed(t)
			before := f.Store.Dump()
			do(t, f, delete(true, ""))
			gone := do(t, f, delete(false, account))
			closed := entries(t, f)[1]
			if plan := reversal(t, f, closed.ID); !slices.Equal(ids(plan.Entries), []string{gone.EntryID, closed.ID}) {
				t.Fatalf("undoing the removal of the transfer takes back %v", ids(plan.Entries))
			}
			if _, err := f.Reverse(t.Context(), closed.ID, yes); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("both removals taken back leave %v", f.Store.Dump())
			}
			f = seed(t)
			before = f.Store.Dump()
			if _, err := f.Undo(t.Context(), do(t, f, delete(true, account))); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("one removal taken back: %v, left %v", err, f.Store.Dump())
			}
		})
	}
}

func TestObstacles(t *testing.T) {
	account := domain.Account{ID: "x", Name: "X", Currency: "USD", OpeningBalance: money.New(5, "USD")}
	for _, tt := range []struct {
		name  string
		setup func(t *testing.T, f *kerneltest.Fixture) string
		want  kernel.Obstacle
	}{
		{"from an earlier version", func(t *testing.T, f *kerneltest.Fixture) string {
			kerneltest.Seed(t, f, kernel.History, auditlog.Entry{ID: "old", At: f.Now(), Summary: "Added a category"})
			return "old"
		}, kernel.NoValues},
		{"with a secret", func(t *testing.T, f *kerneltest.Fixture) string {
			return do(t, f, kernel.Command{Name: "test.prefs", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", `{"serverToken":"x"}`)
			}}).EntryID
		}, kernel.NoValues},
		{"too large", func(t *testing.T, f *kerneltest.Fixture) string {
			kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "a", Name: "photo.png", Bytes: make([]byte, 3<<20)})
			return do(t, f, kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				_, err := kernel.Delete(tx, kernel.Artifacts, "a")
				return err
			}}).EntryID
		}, kernel.NoValues},
		{"with another way back", func(t *testing.T, f *kerneltest.Fixture) string {
			cmd := put("test.repair", category("a", "A"))
			cmd.Final = "test.final"
			return do(t, f, cmd).EntryID
		}, kernel.Final},
		{"too old", func(t *testing.T, f *kerneltest.Fixture) string {
			id := do(t, f, put("test.add", category("a", "A"))).EntryID
			f.Clock.Set(f.Now().AddDate(0, 0, 91))
			return id
		}, kernel.TooOld},
		{"changed without an entry", func(t *testing.T, f *kerneltest.Fixture) string {
			id := do(t, f, put("test.add", category("a", "A"))).EntryID
			f.Store.Write(t, "categories", "a", category("a", "B"))
			return id
		}, kernel.ChangedSince},
		{"changed without an entry, and changed back", func(t *testing.T, f *kerneltest.Fixture) string {
			id := do(t, f, put("test.add", category("a", "A"))).EntryID
			f.Store.Write(t, "categories", "a", category("a", "B"))
			do(t, f, put("test.put", category("a", "A")))
			return id
		}, kernel.ChangedSince},
		{"used by something without an entry", func(t *testing.T, f *kerneltest.Fixture) string {
			id := do(t, f, put("test.add", category("a", "A"))).EntryID
			kerneltest.Seed(t, f, kernel.Accounts, account)
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "x", CategoryID: "a", Amount: money.New(-1, "USD")})
			return id
		}, kernel.InUse},
		{"put back over a newer change", func(t *testing.T, f *kerneltest.Fixture) string {
			do(t, f, put("test.add", category("a", "A")))
			receipt := do(t, f, rename("a", func(string) string { return "B" }))
			if _, err := f.Reverse(t.Context(), receipt.EntryID, yes); err != nil {
				t.Fatal(err)
			}
			do(t, f, rename("a", func(string) string { return "C" }))
			do(t, f, rename("a", func(string) string { return "A" }))
			return receipt.EntryID
		}, kernel.ChangedSince},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := kerneltest.New(t)
			id := tt.setup(t, f)
			before := f.Store.Dump()
			if got := reversal(t, f, id); got.Obstacle != tt.want || got.ObstacleTable == "" || got.ObstacleID == "" {
				t.Errorf("got %q for %s %q, want %q", got.Obstacle, got.ObstacleTable, got.ObstacleID, tt.want)
			}
			// A page asks about the entry alone first. What it is told is what an undo says, unless the
			// records are in the way.
			alone := tt.want
			if tt.want == kernel.InUse || tt.want == kernel.ChangedSince {
				alone = kernel.NoObstacle
			}
			entry, _ := auditlog.NewTrail(entries(t, f)).Entry(id)
			if got := kernel.ObstacleOf(entry, f.Now()); got != alone {
				t.Errorf("the entry alone says %q, want %q", got, alone)
			}
			code := kernel.ProblemUndo + string(tt.want)
			if tt.want == kernel.Final {
				code = "test.final" // in its own words
			}
			if _, err := f.Reverse(t.Context(), id, yes); problem(err) != code || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("got %v", err)
			}
		})
	}
}

// What a plan shows is what the undo leaves, with reactions registered and undoing on.
func TestAfterIsWhatTheUndoLeaves(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{{Name: "test.shout", Tables: []string{"categories"}, Run: func(tx *kernel.Tx) error {
			return kernel.SetValue(tx, kernel.Values, "plan.framework", `"changed at `+tx.Now().String()+`"`)
		}}}
	})
	added := do(t, f, put("test.add", category("a", "A")))
	f.Clock.Set(f.Now().Add(time.Hour))
	do(t, f, rename("a", func(string) string { return "B" }))
	for range 3 { // undo, put back, undo
		var categories []domain.Category
		var value string
		if _, err := f.Reverse(t.Context(), added.EntryID, func(_ *kernel.Tx, r kernel.Reversal) (err error) {
			var errValue error
			categories, err = kernel.List(r.After(), kernel.Categories)
			value, _, errValue = kernel.Value(r.After(), kernel.Values, "plan.framework")
			return errors.Join(err, errValue)
		}); err != nil {
			t.Fatal(err)
		}
		left, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
			value, _, err := kernel.Value(r, kernel.Values, "plan.framework")
			return value, err
		})
		if err != nil || left != value || !slices.Equal(called(categories), called(kerneltest.All(t, f, kernel.Categories))) {
			t.Errorf("the plan said %v and %q, it left %v and %q (%v)", categories, value, kerneltest.All(t, f, kernel.Categories), left, err)
		}
	}
	if _, err := f.Reverse(t.Context(), added.EntryID, func(tx *kernel.Tx, _ kernel.Reversal) error {
		return kernel.Put(tx, kernel.Categories, category("b", "B"))
	}); !errors.Is(err, kernel.ErrInternal) {
		t.Errorf("agreeing wrote something: %v", err)
	}
}

func called(categories []domain.Category) []string {
	var out []string
	for _, c := range categories {
		out = append(out, c.Name)
	}
	return out
}

// Recorded says that a record is untouched exactly when an undo does not find it changed.
func TestRecorded(t *testing.T) {
	f := kerneltest.New(t)
	id := do(t, f, put("test.add", category("a", "A"))).EntryID
	untouched := func() bool {
		ok, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (bool, error) {
			_, ok, err := kernel.Recorded(r, entries(t, f)[0].Changes[0])
			return ok, err
		})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !untouched() || reversal(t, f, id).Obstacle != kernel.NoObstacle {
		t.Error("a record as its change left it counts as changed")
	}
	f.Store.Write(t, "categories", "a", category("a", "B"))
	if untouched() || reversal(t, f, id).Obstacle != kernel.ChangedSince {
		t.Error("a changed record counts as untouched")
	}
}

// The history also comes from other devices, backups and other versions of the app. An entry that
// does not have what this version needs is refused, and never writes half a value (#597).
func TestDamagedEntriesAreRefused(t *testing.T) {
	const whole, inParts = "plan.framework", "cashflux:prefs"
	setting := func(value string) kernel.Command {
		return kernel.Command{Name: "test.set", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return errors.Join(kernel.SetValue(tx, kernel.Values, whole, value),
				kernel.SetValue(tx, kernel.SettingValues, inParts, `{"weekStart":`+value+`}`), kernel.Put(tx, kernel.Categories, category("a", "A"+value)))
		}}
	}
	raw := func(text string) json.RawMessage { return json.RawMessage(text) }
	at := func(e *auditlog.Entry, id string) *auditlog.RecordChange {
		return &e.Changes[slices.IndexFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.ID == id })]
	}
	for name, damage := range map[string]func(e *auditlog.Entry){
		"no field for a whole value":        func(e *auditlog.Entry) { at(e, whole).Fields = nil },
		"a part of a whole value":           func(e *auditlog.Entry) { at(e, whole).Fields[0].Key = "weekStart" },
		"two fields for a whole value":      func(e *auditlog.Entry) { c := at(e, whole); c.Fields = append(c.Fields, c.Fields[0]) },
		"a whole value without its value":   func(e *auditlog.Entry) { at(e, whole).Fields[0].Before = nil },
		"a whole value that is no text":     func(e *auditlog.Entry) { at(e, whole).Fields[0].Before = raw(`1`) },
		"the whole for a value in parts":    func(e *auditlog.Entry) { at(e, inParts).Fields[0].Key = "" },
		"no field for a value in parts":     func(e *auditlog.Entry) { at(e, inParts).Fields = nil },
		"a part twice":                      func(e *auditlog.Entry) { c := at(e, inParts); c.Fields = append(c.Fields, c.Fields[0]) },
		"a part without values":             func(e *auditlog.Entry) { f := &at(e, inParts).Fields[0]; f.Before, f.After = nil, nil },
		"a part that is a secret":           func(e *auditlog.Entry) { at(e, inParts).Fields[0].Key = "serverToken" },
		"the whole for a record":            func(e *auditlog.Entry) { at(e, "a").Fields[0].Key = "" },
		"a part this version has not":       func(e *auditlog.Entry) { at(e, "a").Fields[0].Key = "fromTheFuture" },
		"a part of the wrong kind":          func(e *auditlog.Entry) { at(e, "a").Fields[0].Before = raw(`{"x":1}`) },
		"a record twice":                    func(e *auditlog.Entry) { e.Changes = append(e.Changes, *at(e, "a")) },
		"a record of no kind":               func(e *auditlog.Entry) { at(e, "a").Table = "nothing" },
		"the history itself":                func(e *auditlog.Entry) { at(e, "a").Table = "audit_log" },
		"a record that was never there":     func(e *auditlog.Entry) { c := at(e, "a"); c.Before, c.After = "", "" },
		"a removed record without its data": func(e *auditlog.Entry) { at(e, "a").After = "" },
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			do(t, f, setting("1"))
			do(t, f, setting("0"))
			e := entries(t, f)[0]
			damage(&e)
			kerneltest.Seed(t, f, kernel.History, e)
			before := f.Store.Dump()
			if got := reversal(t, f, e.ID); got.Obstacle != kernel.NoValues {
				t.Errorf("got %q", got.Obstacle)
			}
			if _, err := f.Reverse(t.Context(), e.ID, yes); problem(err) != kernel.ProblemUndo+string(kernel.NoValues) || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("got %v", err)
			}
		})
	}
}

// A removed record only comes back as what it was, and without anything that is kept out of the
// history.
func TestDamagedRemovedRecordsDoNotComeBack(t *testing.T) {
	const prefs = "cashflux:prefs"
	for name, damage := range map[string]func(c *auditlog.RecordChange){
		"another record": func(c *auditlog.RecordChange) { c.Record = json.RawMessage(`{"ID":"b","Name":"Other"}`) },
		"no record":      func(c *auditlog.RecordChange) { c.Record = json.RawMessage(`[]`) },
		"nothing":        func(c *auditlog.RecordChange) { c.Record = nil },
		"with a secret in": func(c *auditlog.RecordChange) {
			c.Table, c.ID, c.Record = "settingskv", prefs, json.RawMessage(`"{\"weekStart\":1,\"serverToken\":\"x\"}"`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Store.Write(t, "settingskv", prefs, `{"weekStart":1}`)
			do(t, f, kernel.Command{Name: "test.clear", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.ClearValue(tx, kernel.SettingValues, prefs)
			}})
			values := entries(t, f)[0].Changes[0]
			do(t, f, put("test.add", category("b", "B")))
			do(t, f, remove("test.remove", "b"))
			e := entries(t, f)[0]
			if name == "with a secret in" {
				e.Changes[0].Before = values.Before // the check does not cover what is hidden
			}
			damage(&e.Changes[0])
			kerneltest.Seed(t, f, kernel.History, e)
			if got := reversal(t, f, e.ID); got.Obstacle != kernel.NoValues {
				t.Errorf("got %q", got.Obstacle)
			}
		})
	}
}

// Asking for an undo asks for what it took back.
func TestReversingAnUndoPutsBack(t *testing.T) {
	f := kerneltest.New(t)
	added := do(t, f, put("test.add", category("a", "A")))
	undo, err := f.Reverse(t.Context(), added.EntryID, yes)
	if err != nil {
		t.Fatal(err)
	}
	if plan := reversal(t, f, undo.EntryID); !plan.PutsBack || len(plan.Entries) != 1 || plan.Entries[0].ID != undo.EntryID {
		t.Fatalf("the plan is %+v", plan)
	}
	if _, err := f.Reverse(t.Context(), undo.EntryID, yes); err != nil || len(kerneltest.All(t, f, kernel.Categories)) != 1 {
		t.Errorf("it is not back: %v", err)
	}
}

// A payment that was taken back does not return to an account that was taken back after it. Once the
// account is there again, so can the payment be.
func TestNothingReturnsWithoutWhatItPointsTo(t *testing.T) {
	putRecord := func(name string, plan func(tx *kernel.Tx) error) kernel.Command {
		return kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: plan}
	}
	f := kerneltest.New(t)
	account := do(t, f, putRecord("test.account", func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Accounts, domain.Account{ID: "x", Name: "X", Currency: "USD", OpeningBalance: money.New(5, "USD")})
	}))
	payment := do(t, f, putRecord("test.payment", func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "x", Amount: money.New(-1, "USD")})
	}))
	paymentGone, err := f.Undo(t.Context(), payment)
	if err != nil {
		t.Fatal(err)
	}
	accountGone, err := f.Undo(t.Context(), account)
	if err != nil {
		t.Fatal(err)
	}
	before := f.Store.Dump()
	if _, err := f.Reverse(t.Context(), paymentGone.EntryID, yes); problem(err) != kernel.ProblemUndo+string(kernel.InUse) {
		t.Errorf("from the history: %v", err)
	}
	if _, err := f.Undo(t.Context(), paymentGone); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("from the message: %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("a refused undo changed something: %v", f.Store.Dump())
	}
	if _, err := f.Undo(t.Context(), accountGone); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), paymentGone); err != nil || len(kerneltest.All(t, f, kernel.Transactions)) != 1 {
		t.Errorf("with its account there again: %v", err)
	}
}

func TestStandingOf(t *testing.T) {
	f := kerneltest.New(t)
	standing := func(id string) [2]bool {
		of, err := kernel.Query(t.Context(), f.Kernel, kernel.StandingOf)
		if err != nil {
			t.Fatal(err)
		}
		undone, known := of(id)
		return [2]bool{undone, known}
	}
	added := do(t, f, put("test.add", category("a", "Food")))
	if got := standing(added.EntryID); got != [2]bool{false, true} {
		t.Errorf("after the command: %v", got)
	}
	undo, err := f.Reverse(t.Context(), added.EntryID, yes)
	if err != nil {
		t.Fatal(err)
	}
	if got := standing(added.EntryID); got != [2]bool{true, true} {
		t.Errorf("after the undo: %v", got)
	}
	if _, err := f.Reverse(t.Context(), undo.EntryID, yes); err != nil {
		t.Fatal(err)
	}
	if got := standing(added.EntryID); got != [2]bool{false, true} {
		t.Errorf("put back: %v", got)
	}
	if got := standing("nothing"); got != [2]bool{false, false} {
		t.Errorf("an entry that is not there: %v", got)
	}
}

// Members who may only change their own things cannot undo what another member did for themselves.
func TestOwnChangesAreUndoneByTheirMember(t *testing.T) {
	entry := auditlog.Entry{Needs: "own", MemberID: "sam"}
	if got := kernel.AccessOf(entry, kernel.Actor{MemberID: "sam"}); got != kernel.EditOwn {
		t.Errorf("their own: %v", got)
	}
	if got := kernel.AccessOf(entry, kernel.Actor{MemberID: "kim"}); got != kernel.EditRecords {
		t.Errorf("somebody else's: %v", got)
	}
}

// The message of a command that somebody has done over since no longer undoes anything, also when
// the record looks the same (#594).
func TestUndoFromTheMessageTakesNothingElseBack(t *testing.T) {
	f := kerneltest.New(t)
	do(t, f, put("test.add", category("a", "A")))
	first := do(t, f, rename("a", func(string) string { return "B" }))
	do(t, f, rename("a", func(string) string { return "A" }))
	do(t, f, rename("a", func(string) string { return "B" }))
	if _, err := f.Undo(t.Context(), first); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("got %v, want ErrConflict", err)
	}
	last := do(t, f, rename("a", func(string) string { return "C" }))
	undo, err := f.Undo(t.Context(), last)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), last); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("undoing twice: %v", err)
	}
	if _, err := f.Undo(t.Context(), undo); err != nil || kerneltest.All(t, f, kernel.Categories)[0].Name != "C" {
		t.Errorf("redo: %v", err)
	}
	if _, err := f.Undo(t.Context(), undo); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("redoing twice: %v", err)
	}
}

// clockAhead returns another device of the household whose clock is ahead. What it writes is here at once.
func clockAhead(t *testing.T, f *kerneltest.Fixture, by time.Duration) *kerneltest.Fixture {
	t.Helper()
	clock := &kerneltest.Clock{}
	clock.Set(f.Now().Add(by))
	other, err := kernel.New(kernel.Config{Storage: f.Store, Clock: clock, Identity: f.Identity})
	if err != nil {
		t.Fatal(err)
	}
	return &kerneltest.Fixture{Kernel: other, Store: f.Store, Clock: clock, Identity: f.Identity}
}

// An entry with a later time that was here already is not in the way of undoing from the message: it
// comes from a device whose clock is ahead, or from before this one's was set back. Earlier versions gave what they
// did after it their own time all the same.
func TestUndoFromTheMessageAfterAnEntryFromAClockThatIsAhead(t *testing.T) {
	to := func(name string) kernel.Command { return rename("a", func(string) string { return name }) }
	for name, mine := range map[string][]string{
		"something else": {"C"}, "back": {"A"}, "back and there again": {"A", "B"},
		"something else, earlier": {"C"}, "back, earlier": {"A"}, "back and there again, earlier": {"A", "B"},
	} {
		t.Run(name, func(t *testing.T) {
			earlier := strings.HasSuffix(name, "earlier")
			f := kerneltest.New(t)
			do(t, f, put("test.add", category("a", "A")))
			do(t, clockAhead(t, f, 3*time.Hour), to("B"))
			before, last := "B", kernel.Receipt{}
			for i, value := range mine {
				if i > 0 {
					before = mine[i-1]
				}
				last = do(t, f, to(value))
				if earlier {
					e, _ := auditlog.NewTrail(entries(t, f)).Entry(last.EntryID)
					e.At = f.Now().Add(time.Duration(i+1) * time.Second)
					f.Store.Write(t, kernel.History.Table(), e.ID, e)
				}
			}
			after := mine[len(mine)-1]
			for _, want := range []string{before, after, before, after} { // undone, put back, and both again
				var err error
				if last, err = f.Undo(t.Context(), last); err != nil {
					t.Fatalf("getting back to %s: %v", want, err)
				}
				if got := kerneltest.All(t, f, kernel.Categories)[0].Name; got != want {
					t.Errorf("it is called %s, want %s", got, want)
				}
			}
		})
	}
}

// What another device changed after the message and changed back still stands in the way (#594).
func TestUndoFromTheMessageSeesWhatCameAfterItFromAClockThatIsAhead(t *testing.T) {
	f := kerneltest.New(t)
	do(t, f, put("test.add", category("a", "A")))
	other := clockAhead(t, f, 3*time.Hour)
	do(t, other, rename("a", func(string) string { return "B" }))
	receipt := do(t, f, rename("a", func(string) string { return "C" }))
	do(t, other, rename("a", func(string) string { return "D" }))
	do(t, other, rename("a", func(string) string { return "C" }))
	if _, err := f.Undo(t.Context(), receipt); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("got %v, want ErrConflict", err)
	}
}

// A command that says its way back is another one has no undo in its message either, and one that
// changed too much says that its message is the only chance.
func TestReceiptSaysWhetherThereIsAnUndo(t *testing.T) {
	f := kerneltest.New(t)
	cmd := put("test.repair", category("a", "A"))
	cmd.Final = "test.final"
	receipt := do(t, f, cmd)
	if _, err := f.Undo(t.Context(), receipt); receipt.Final != "test.final" || receipt.OnlyNow || problem(err) != "test.final" {
		t.Errorf("got %+v, %v", receipt, err)
	}
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "a", Name: "photo.png", Bytes: make([]byte, 3<<20)})
	receipt = do(t, f, kernel.Command{Name: "test.remove", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Artifacts, "a")
		return err
	}})
	if !receipt.OnlyNow {
		t.Error("the receipt of a change that is too large does not say so")
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Errorf("the message cannot undo it: %v", err)
	}
}

func TestReverseNeedsWhatTheCommandNeeded(t *testing.T) {
	f := kerneltest.New(t)
	member := kernel.Command{Name: "members.add", Needs: kernel.ManageMembers, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Members, domain.Member{ID: "m", Name: "Sam"})
	}}
	entry := do(t, f, member).EntryID
	records := do(t, f, put("test.add", category("a", "A"))).EntryID
	f.Identity.Become(domain.RoleAdmin)
	if _, err := f.Reverse(t.Context(), entry, yes); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("an admin undid adding a member: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := f.Reverse(t.Context(), records, yes); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer undid a change: %v", err)
	}
	f.Identity.Become(domain.RoleOwner)
	if _, err := f.Reverse(t.Context(), entry, yes); err != nil {
		t.Fatal(err)
	}
	f.Identity.Become(domain.RoleAdmin)
	if _, err := f.Reverse(t.Context(), entry, yes); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("an admin put the member back: %v", err)
	}
}

// Parts of a view and secrets stay as they are when the rest of a value is undone.
func TestReversePutsBackPartsOfAValue(t *testing.T) {
	f := kerneltest.New(t)
	prefs := func(raw string) kernel.Command {
		return kernel.Command{Name: "test.prefs", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return errors.Join(kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", raw),
				kernel.PutSettings(tx, settings.Settings{BaseCurrency: "EUR"}),
				kernel.SetValue(tx, kernel.Values, "plan.framework", raw))
		}}
	}
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"theme":"dark","serverToken":"x","weekStart":1}`)
	receipt := do(t, f, prefs(`{"theme":"dark","serverToken":"x","weekStart":0,"payCycleAnchor":"2026-01-02"}`))
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"payCycleAnchor":"2026-01-02","theme":"light","serverToken":"y","weekStart":0}`)
	if _, err := f.Reverse(t.Context(), receipt.EntryID, yes); err != nil {
		t.Fatal(err)
	}
	var text string
	if err := json.Unmarshal([]byte(f.Store.Dump()["settingskv"]["cashflux:prefs"]), &text); err != nil || text != `{"serverToken":"y","theme":"light","weekStart":1}` {
		t.Errorf("got %s, %v", text, err)
	}
	if left := f.Store.Dump(); left["appkv"] != nil || left["settings"] != nil {
		t.Errorf("left %v", left)
	}
}

// Two devices that undo the same thing make the same entry, so it counts once when they meet.
func TestUndoingOnTwoDevicesIsUndoingOnce(t *testing.T) {
	a, b := kerneltest.New(t), kerneltest.New(t)
	entry := do(t, a, put("test.add", category("a", "A"))).EntryID
	copyTo := func(from, to *kerneltest.Fixture) {
		kerneltest.Seed(t, to, kernel.History, kerneltest.All(t, from, kernel.History)...)
	}
	copyTo(a, b)
	kerneltest.Seed(t, b, kernel.Categories, category("a", "A"))
	b.Clock.Set(b.Now().Add(time.Hour))
	for _, f := range []*kerneltest.Fixture{a, b} {
		if _, err := f.Reverse(t.Context(), entry, yes); err != nil {
			t.Fatal(err)
		}
	}
	copyTo(a, b)
	if got := entries(t, b); len(got) != 2 {
		t.Errorf("the undo is there %d times", len(got)-1)
	}
	if _, err := b.Reverse(t.Context(), entry, yes); err != nil || len(kerneltest.All(t, b, kernel.Categories)) != 1 {
		t.Errorf("it cannot be put back: %v", err)
	}
}

func TestTrimHistory(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.History, auditlog.Entry{ID: "undated", Summary: "x"}, auditlog.Entry{ID: "ancient", At: f.Now().AddDate(-1, 0, -1)})
	do(t, f, put("test.add", category("a", "A")))
	renamed := do(t, f, rename("a", func(string) string { return "B" }))
	f.Clock.Set(f.Now().AddDate(0, 0, 91))
	fresh := do(t, f, rename("a", func(string) string { return "C" }))
	if receipt, err := f.TrimHistory(t.Context()); err != nil || receipt.EntryID != "" {
		t.Fatalf("got %+v, %v", receipt, err)
	}
	got := entries(t, f)
	if len(got) != 4 || got[0].Dropped || got[0].ID != fresh.EntryID || got[3].ID != "undated" {
		t.Fatalf("left %+v", got)
	}
	if old := got[1]; old.ID != renamed.EntryID || !old.Dropped || old.Changes[0].Fields[0].Key != "name" || old.Changes[0].Fields[0].Before != nil || old.Changes[0].Name != "B" {
		t.Errorf("the old entry is %+v", old)
	}
	if again, err := f.TrimHistory(t.Context()); err != nil || again.Changed() {
		t.Errorf("trimming again changed %+v, %v", again.Changes, err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := f.TrimHistory(t.Context()); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer trimmed: %v", err)
	}
}

// An import is one entry of a size that a backup and a sync can carry.
func TestSizeOfALargeImport(t *testing.T) {
	const lines = 5000
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: kernel.NewID(), Name: "Checking", Currency: "USD"})
	account := kerneltest.All(t, f, kernel.Accounts)[0].ID
	receipt := do(t, f, kernel.Command{Name: "documents.import", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for i := range lines {
			if err := kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: kernel.NewID(), AccountID: account, Date: tx.Today().AddDate(0, 0, -i%900),
				Payee: fmt.Sprintf("Corner Shop %d", i%300), Desc: "CARD PURCHASE 0042", Amount: money.New(int64(-100-i), "USD")}); err != nil {
				return err
			}
		}
		return nil
	}})
	size := func() int { return len(entryRaw(t, f, 0)) }
	added := size()
	start := time.Now()
	if _, err := f.Reverse(t.Context(), receipt.EntryID, yes); err != nil || len(kerneltest.All(t, f, kernel.Transactions)) != 0 {
		t.Fatal(err)
	}
	t.Logf("%d lines: importing them is an entry of %d bytes, undoing it one of %d, in %v", lines, added, size(), time.Since(start))
	if added > 120*lines {
		t.Errorf("the entry has %d bytes, %d for a line", added, added/lines)
	}
}

func entryRaw(t *testing.T, f *kerneltest.Fixture, i int) []byte {
	t.Helper()
	raw, err := json.Marshal(entries(t, f)[i])
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// dice are the same in every run of a test. Their numbers follow the linear congruential generator of
// Knuth's MMIX.
type dice uint64

func (d *dice) roll(sides int) int {
	*d = *d*6364136223846793005 + 1442695040888963407
	return int(uint64(*d) >> 33 % uint64(sides))
}

// Whatever is done and undone in whatever order, the data is what the changes in force make of it:
// ExactlyWhatIsInForce and NoLooseEnds of formal/activity/History.tla. In half of the runs three devices do it
// whose clocks differ.
func TestAnyOrderOfCommandsAndUndos(t *testing.T) {
	names := []string{"a", "b", "c", "d"}
	for seed := range uint64(60) {
		f := kerneltest.New(t)
		random := dice(seed)
		devices := []*kerneltest.Fixture{f}
		if seed%2 == 1 {
			devices = append(devices, clockAhead(t, f, 3*time.Hour), clockAhead(t, f, -3*time.Hour))
		}
		written := make(map[string]map[string]*domain.Category) // by entry
		var order []string
		put := func(entry, id string, to *domain.Category) {
			if written[entry] == nil {
				written[entry] = make(map[string]*domain.Category)
				order = append(order, entry)
			}
			written[entry][id] = to
		}
		var receipts []kernel.Receipt
		for step := range 40 {
			f := devices[random.roll(len(devices))]
			switch random.roll(5) {
			case 0, 1, 2:
				change := make(map[string]*domain.Category)
				for range 1 + random.roll(2) {
					id := names[random.roll(len(names))]
					change[id] = nil
					if random.roll(4) > 0 {
						change[id] = &domain.Category{ID: id, Name: names[random.roll(3)]}
					}
				}
				receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.random", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					for id, to := range change {
						if to == nil {
							if _, err := kernel.Delete(tx, kernel.Categories, id); err != nil {
								return err
							}
						} else if err := kernel.Put(tx, kernel.Categories, *to); err != nil {
							return err
						}
					}
					return nil
				}})
				if err != nil {
					t.Fatal(err)
				}
				for _, c := range receipt.Changes {
					put(receipt.EntryID, c.ID, change[c.ID])
				}
				if receipt.Changed() {
					receipts = append(receipts, receipt)
				}
			case 3:
				if len(order) == 0 {
					continue
				}
				id := order[random.roll(len(order))]
				receipt, err := f.Reverse(t.Context(), id, yes)
				if err != nil {
					if !errors.Is(err, kernel.ErrInvalid) {
						t.Fatalf("seed %d, step %d: %v", seed, step, err)
					}
					continue
				}
				if receipt.Changed() && !isUndo(t, f, receipt) {
					putBack(t, receipt, put)
				}
			default:
				if len(receipts) == 0 {
					continue
				}
				receipt, err := f.Undo(t.Context(), receipts[random.roll(len(receipts))])
				if err != nil && !errors.Is(err, kernel.ErrConflict) && !errors.Is(err, kernel.ErrInvalid) {
					t.Fatalf("seed %d, step %d: %v", seed, step, err)
				}
				if err == nil {
					receipts = append(receipts, receipt)
					if !isUndo(t, f, receipt) {
						putBack(t, receipt, put)
					}
				}
			}
			trail := auditlog.NewTrail(entries(t, f))
			want := make(map[string]domain.Category)
			for _, entry := range order {
				if e, ok := trail.Entry(entry); !ok || !trail.InForce(e) {
					continue
				}
				for id, to := range written[entry] {
					delete(want, id)
					if to != nil {
						want[id] = *to
					}
				}
			}
			got := make(map[string]domain.Category)
			for _, c := range kerneltest.All(t, f, kernel.Categories) {
				got[c.ID] = c
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d, step %d: the household has %v, the changes in force make %v", seed, step, got, want)
			}
		}
	}
}

func isUndo(t *testing.T, f *kerneltest.Fixture, receipt kernel.Receipt) bool {
	t.Helper()
	e, _ := auditlog.NewTrail(entries(t, f)).Entry(receipt.EntryID)
	return e.IsUndo()
}

func putBack(t *testing.T, receipt kernel.Receipt, put func(entry, id string, to *domain.Category)) {
	t.Helper()
	for _, c := range receipt.Changes {
		if c.After == nil {
			put(receipt.EntryID, c.ID, nil)
			continue
		}
		var to domain.Category
		if err := json.Unmarshal(c.After, &to); err != nil {
			t.Fatal(err)
		}
		put(receipt.EntryID, c.ID, &to)
	}
}
