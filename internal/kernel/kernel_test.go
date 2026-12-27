// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func category(id, name string) domain.Category { return domain.Category{ID: id, Name: name} }

func put(name string, records ...domain.Category) kernel.Command {
	return kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, record := range records {
			if err := kernel.Put(tx, kernel.Categories, record); err != nil {
				return err
			}
		}
		return nil
	}}
}

func rename(id string, change func(string) string) kernel.Command {
	return kernel.Command{Name: "test.rename", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		record, err := kernel.Require(tx, kernel.Categories, id)
		if err != nil {
			return err
		}
		record.Name = change(record.Name)
		return kernel.Put(tx, kernel.Categories, record)
	}}
}

func TestNewNamesWhatIsMissing(t *testing.T) {
	if _, err := kernel.New(kernel.Config{}); err == nil {
		t.Fatal("a kernel without storage was accepted")
	}
	f := kerneltest.New(t)
	_, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity,
		Reactions: []kernel.Hook{{Name: "no tables", Run: func(*kernel.Tx) error { return nil }}}})
	if err == nil {
		t.Fatal("a hook without tables was accepted")
	}
}

func TestDoRefusesIncompleteCommands(t *testing.T) {
	f := kerneltest.New(t)
	nothing := func(*kernel.Tx) error { return nil }
	for name, cmd := range map[string]kernel.Command{
		"no name": {Needs: kernel.EditRecords, Plan: nothing},
		"no plan": {Name: "test.x", Needs: kernel.EditRecords},
	} {
		if _, err := f.Do(t.Context(), cmd); !errors.Is(err, kernel.ErrInternal) {
			t.Errorf("%s: got %v, want ErrInternal", name, err)
		}
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.x", Plan: nothing}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a command that does not state its access: got %v, want ErrForbidden", err)
	}
}

func TestAccessByRole(t *testing.T) {
	all := []kernel.Access{kernel.EditRecords, kernel.ManageMembers, kernel.EditOwn, kernel.Automatic}
	allowed := map[domain.MemberRole][]bool{
		domain.RoleOwner:  {true, true, true, true},
		domain.RoleAdmin:  {true, false, true, true},
		domain.RoleViewer: {false, false, true, false},
		"":                {false, false, false, false},
		"intruder":        {false, false, false, false},
	}
	for role, want := range allowed {
		f := kerneltest.New(t)
		f.Identity.Become(role)
		for i, needs := range all {
			cmd := put("test.put", category("a", "A"))
			cmd.Needs = needs
			_, err := f.Do(t.Context(), cmd)
			if got := err == nil; got != want[i] || f.Allows(needs) != want[i] {
				t.Errorf("role %q access %d: permitted %v, want %v (%v)", role, needs, got, want[i], err)
			}
		}
		if f.Allows(0) || f.Allows(99) {
			t.Errorf("role %q was allowed an access that does not exist", role)
		}
	}
}

// Somebody who could not be read may do nothing, whatever role is there, and is told that and not that
// they may only look.
func TestAnUnreadMemberMayDoNothing(t *testing.T) {
	for _, role := range []domain.MemberRole{domain.RoleOwner, domain.RoleAdmin, domain.RoleViewer, ""} {
		f := kerneltest.New(t)
		kept, err := f.Do(t.Context(), put("test.put", category("a", "A")))
		if err != nil {
			t.Fatal(err)
		}
		f.Identity.Become(role)
		f.Identity.BecomeUnread()
		before := f.Store.Dump()
		tries := map[string]func() error{
			"undo": func() error { _, err := f.Undo(t.Context(), kept); return err },
		}
		for _, needs := range []kernel.Access{kernel.EditRecords, kernel.ManageMembers, kernel.EditOwn, kernel.Automatic} {
			cmd := put("test.put", category("b", "B"))
			cmd.Needs = needs
			tries[fmt.Sprint("access ", needs)] = func() error { _, err := f.Do(t.Context(), cmd); return err }
			tries[fmt.Sprint("series ", needs)] = func() error {
				_, err := f.Together(t.Context(), kernel.Command{Name: "test.series", Needs: needs}, func(ctx context.Context, _ *kernel.Tx) error {
					_, err := f.Do(ctx, cmd)
					return err
				})
				return err
			}
			if f.Allows(needs) {
				t.Errorf("role %q: access %d is allowed", role, needs)
			}
		}
		for name, try := range tries {
			if err := try(); !errors.Is(err, kernel.ErrUnread) || !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("role %q, %s: got %v, want ErrUnread", role, name, err)
			}
		}
		if after := f.Store.Dump(); !reflect.DeepEqual(after, before) {
			t.Errorf("role %q: something was written", role)
		}
	}
	if viewer := (kernel.Actor{Role: domain.RoleViewer}); errors.Is(viewer.Refusal(), kernel.ErrUnread) {
		t.Error("a member who may only look is told that they could not be read")
	}
}

func TestFailuresWriteNothing(t *testing.T) {
	boom := errors.New("boom")
	failing := func(tx *kernel.Tx) error { return boom }
	tests := map[string]struct {
		configure func(*kernel.Config)
		plan      func(*kernel.Tx) error
		want      error
	}{
		"plan fails after staging": {plan: failing, want: boom},
		"plan panics":              {plan: func(*kernel.Tx) error { panic("bug") }, want: kernel.ErrInternal},
		"reaction fails": {want: boom, configure: func(c *kernel.Config) {
			c.Reactions = []kernel.Hook{{Name: "r", Tables: []string{"categories"}, Run: failing}}
		}},
		"invariant refuses": {want: boom, configure: func(c *kernel.Config) {
			c.Invariants = []kernel.Hook{{Name: "i", Tables: []string{"categories"}, Run: failing}}
		}},
		"invariant writes": {want: kernel.ErrInternal, configure: func(c *kernel.Config) {
			c.Invariants = []kernel.Hook{{Name: "i", Tables: []string{"categories"}, Run: func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Categories, category("sneaky", "S"))
			}}}
		}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var options []func(*kernel.Config)
			if test.configure != nil {
				options = append(options, test.configure)
			}
			f := kerneltest.New(t, options...)
			kerneltest.Seed(t, f, kernel.Categories, category("a", "A"))
			before := f.Store.Dump()
			_, err := f.Do(t.Context(), kernel.Command{Name: "test.fail", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				if err := kernel.Put(tx, kernel.Categories, category("a", "changed")); err != nil {
					return err
				}
				if test.plan != nil {
					return test.plan(tx)
				}
				return nil
			}})
			if !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if after := f.Store.Dump(); !reflect.DeepEqual(before, after) {
				t.Errorf("the dataset changed:\n%v\n%v", before, after)
			}
		})
	}
}

func TestStorageFailureIsReported(t *testing.T) {
	f := kerneltest.New(t)
	full := errors.New("disk full")
	f.Store.FailCommits(full)
	if _, err := f.Do(t.Context(), put("test.put", category("a", "A"))); !errors.Is(err, full) {
		t.Fatalf("got %v, want the storage error", err)
	}
	f.Store.FailCommits(nil)
	if got := kerneltest.All(t, f, kernel.Categories); len(got) != 0 {
		t.Fatalf("a failed commit is visible: %v", got)
	}
}

func TestPlanIsRedoneWhenTheDataMoves(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "A"))
	f.Store.BeforeCommit(func() { f.Store.Write(t, "categories", "a", category("a", "A-other")) })
	if _, err := f.Do(t.Context(), rename("a", func(old string) string { return old + "-mine" })); err != nil {
		t.Fatal(err)
	}
	if got := kerneltest.All(t, f, kernel.Categories)[0].Name; got != "A-other-mine" {
		t.Fatalf("got %q: the write in between was lost", got)
	}
}

func TestGivesUpWhenTheDataKeepsMoving(t *testing.T) {
	f := kerneltest.New(t)
	n := 0
	_, err := f.Do(t.Context(), kernel.Command{Name: "test.busy", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		n++
		f.Store.Write(t, "categories", "noise", category("noise", string(rune('a'+n))))
		return kernel.Put(tx, kernel.Categories, category("a", "A"))
	}})
	if !errors.Is(err, kernel.ErrBusy) {
		t.Fatalf("got %v, want ErrBusy", err)
	}
}

func TestStampStopsAnOutdatedForm(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "A"))
	opened, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, kernel.Categories, "a")
	})
	if err != nil {
		t.Fatal(err)
	}
	save := kernel.Command{Name: "test.save", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		record, err := kernel.RequireStamp(tx, kernel.Categories, "a", opened)
		if err != nil {
			return err
		}
		record.Name = "from the form"
		return kernel.Put(tx, kernel.Categories, record)
	}}
	if _, err := f.Do(t.Context(), save); err != nil {
		t.Fatalf("an up-to-date form was refused: %v", err)
	}
	if _, err := f.Do(t.Context(), save); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
}

func TestCreateTwiceIsHarmless(t *testing.T) {
	f := kerneltest.New(t)
	create := func(record domain.Category) (kernel.Receipt, error) {
		return f.Do(t.Context(), kernel.Command{Name: "test.create", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Create(tx, kernel.Categories, record)
		}})
	}
	if r, err := create(category("a", "A")); err != nil || !r.Changed() {
		t.Fatalf("first create: %v, changed %v", err, r.Changed())
	}
	if r, err := create(category("a", "A")); err != nil || r.Changed() {
		t.Fatalf("repeated create: %v, changed %v", err, r.Changed())
	}
	if _, err := create(category("a", "B")); !errors.Is(err, kernel.ErrExists) {
		t.Fatalf("reused id: got %v, want ErrExists", err)
	}
	if _, err := create(category("", "B")); !errors.Is(err, kernel.ErrInternal) {
		t.Fatalf("missing id: got %v, want ErrInternal", err)
	}
}

func TestATxSeesItsOwnWrites(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, category("b", "B"), category("d", "D"))
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.mixed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := errors.Join(
			kernel.Put(tx, kernel.Categories, category("c", "C")),
			kernel.Put(tx, kernel.Categories, category("a", "A")),
			kernel.Put(tx, kernel.Categories, category("d", "D2")),
			kernel.Put(tx, kernel.Categories, category("temporary", "T")),
		); err != nil {
			return err
		}
		for _, id := range []string{"b", "temporary"} {
			if existed, err := kernel.Delete(tx, kernel.Categories, id); err != nil || !existed {
				t.Errorf("delete %q: %v %v", id, existed, err)
			}
		}
		if existed, err := kernel.Delete(tx, kernel.Categories, "never"); err != nil || existed {
			t.Errorf("deleting a missing record: %v %v", existed, err)
		}
		got, err := kernel.List(tx, kernel.Categories)
		want := []domain.Category{category("a", "A"), category("c", "C"), category("d", "D2")}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("list: %v %v", got, err)
		}
		deltas, err := kernel.Deltas(tx, kernel.Categories)
		if err != nil || len(deltas) != 4 {
			t.Errorf("deltas: %v %v", deltas, err)
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(receipt.Changes) != 4 {
		t.Errorf("got %d changes, want 4: the record created and deleted again must not count", len(receipt.Changes))
	}
}

func TestUndoAndRedo(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "A"), category("b", "B"))
	before := f.Store.Dump()
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Categories, "b")
		return errors.Join(err, kernel.Put(tx, kernel.Categories, category("a", "A2")), kernel.Put(tx, kernel.Categories, category("c", "C")))
	}})
	if err != nil {
		t.Fatal(err)
	}
	after := f.Store.Dump()
	undone, err := f.Undo(t.Context(), receipt)
	if err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatalf("undo: %v\n%v", err, f.Store.Dump())
	}
	if _, err := f.Undo(t.Context(), undone); err != nil || !reflect.DeepEqual(f.Store.Dump(), after) {
		t.Fatalf("redo: %v\n%v", err, f.Store.Dump())
	}
	if _, err := f.Undo(t.Context(), kernel.Receipt{}); err != nil {
		t.Fatalf("undoing nothing: %v", err)
	}
}

func TestUndoKeepsLaterEdits(t *testing.T) {
	f := kerneltest.New(t)
	receipt, err := f.Do(t.Context(), put("test.put", category("a", "A"), category("b", "B")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Do(t.Context(), rename("b", func(string) string { return "later" })); err != nil {
		t.Fatal(err)
	}
	before := f.Store.Dump()
	if _, err := f.Undo(t.Context(), receipt); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("a refused undo changed the dataset")
	}
}

func TestUndoNeedsTheSameAccess(t *testing.T) {
	f := kerneltest.New(t)
	receipt, err := f.Do(t.Context(), put("test.put", category("a", "A")))
	if err != nil {
		t.Fatal(err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := f.Undo(t.Context(), receipt); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("got %v, want ErrForbidden", err)
	}
}

func TestReactionsCommitWithTheCommand(t *testing.T) {
	runs := 0
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{{Name: "test.count", Tables: []string{"categories"}, Run: func(tx *kernel.Tx) error {
			runs++
			tx.Notify("test.counted", runs)
			return kernel.SetValue(tx, kernel.Values, "plan.framework", "categories")
		}}}
	})
	receipt, err := f.Do(t.Context(), put("test.put", category("a", "A")))
	if err != nil || len(receipt.Changes) != 2 || len(receipt.Notices) != 1 {
		t.Fatalf("got %+v, %v", receipt, err)
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.other", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, "x", "y")
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if runs != 1 {
		t.Fatalf("the reaction ran %d times, want 1", runs)
	}
	if _, ok := f.Store.Dump()["appkv"]["plan.framework"]; ok {
		t.Fatal("undo left the reaction's record behind")
	}
}

type observer func(context.Context, kernel.Receipt)

func (o observer) Committed(ctx context.Context, r kernel.Receipt) { o(ctx, r) }

func TestObserversSeeCommitsInOrder(t *testing.T) {
	var f *kerneltest.Fixture
	var seen []string
	f = kerneltest.New(t, func(c *kernel.Config) {
		c.Observers = []kernel.Observer{
			observer(func(ctx context.Context, r kernel.Receipt) {
				if r.Command == "test.first" {
					if _, err := f.Do(ctx, put("test.second", category("b", "B"))); err != nil {
						t.Errorf("a command from an observer: %v", err)
					}
				}
				seen = append(seen, r.Command)
			}),
			observer(func(context.Context, kernel.Receipt) { panic("bad observer") }),
		}
	})
	if _, err := f.Do(t.Context(), put("test.first", category("a", "A"))); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Do(t.Context(), put("test.nothing", category("a", "A"))); err != nil {
		t.Fatal(err)
	}
	if want := []string{"test.first", "test.second"}; !reflect.DeepEqual(seen, want) {
		t.Fatalf("got %v, want %v", seen, want)
	}
}

func TestACommandInsideAPlanIsRefused(t *testing.T) {
	f := kerneltest.New(t)
	_, err := f.Do(t.Context(), kernel.Command{Name: "test.outer", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := f.Do(tx.Context(), put("test.inner", category("a", "A")))
		return err
	}})
	if !errors.Is(err, kernel.ErrInternal) {
		t.Fatalf("got %v, want ErrInternal", err)
	}
}

func TestChangingARecordInPlaceIsCaught(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "t", AccountID: "checking", Amount: money.New(-100, "USD"), Tags: []string{"food"}})
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		all, err := kernel.List(r, kernel.Transactions)
		all[0].Tags[0] = "changed"
		return 0, err
	})
	if !errors.Is(err, kernel.ErrInternal) {
		t.Fatalf("got %v, want ErrInternal", err)
	}
	if got := kerneltest.All(t, f, kernel.Transactions)[0].Tags[0]; got != "food" {
		t.Fatalf("the damaged copy stayed cached: %q", got)
	}
}

func TestQueryStartsOverOnANewVersion(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "A"))
	first := true
	got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		accounts, err := kernel.List(r, kernel.Accounts)
		if err != nil {
			return 0, err
		}
		if first {
			first = false
			f.Store.Write(t, "accounts", "x", domain.Account{ID: "x"})
			f.Store.Write(t, "categories", "b", category("b", "B"))
		}
		categories, err := kernel.List(r, kernel.Categories)
		return len(accounts)*10 + len(categories), err
	})
	if err != nil || got != 12 {
		t.Fatalf("got %d, %v: the two tables came from different versions", got, err)
	}
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) { panic("bug") }); !errors.Is(err, kernel.ErrInternal) {
		t.Fatalf("a panicking query: got %v, want ErrInternal", err)
	}
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) { return 0, kernel.ErrStale }); !errors.Is(err, kernel.ErrBusy) {
		t.Fatalf("a query that never settles: got %v, want ErrBusy", err)
	}
}

func TestCancelledContext(t *testing.T) {
	f := kerneltest.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancelling := put("test.put", category("a", "A"))
	plan := cancelling.Plan
	cancelling.Plan = func(tx *kernel.Tx) error { cancel(); return plan(tx) }
	for range 2 {
		if _, err := f.Do(ctx, cancelling); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want context.Canceled", err)
		}
	}
	if len(f.Store.Dump()) != 0 {
		t.Fatal("a cancelled command wrote")
	}
}

func TestSettingsAndValues(t *testing.T) {
	f := kerneltest.New(t)
	read := func() settings.Settings {
		value, err := kernel.Query(t.Context(), f.Kernel, kernel.Settings)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	if got := read().BaseCurrency; got != "USD" {
		t.Fatalf("default base currency: got %q", got)
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return errors.Join(
			kernel.PutSettings(tx, settings.Settings{BaseCurrency: "EUR", OpenAIKey: "secret"}),
			kernel.SetValue(tx, kernel.SettingValues, "plan.q.a", "1"),
			kernel.SetValue(tx, kernel.SettingValues, "plan.q.b", "2"),
			kernel.ClearValue(tx, kernel.SettingValues, "plan.q.b"),
			kernel.ClearValue(tx, kernel.SettingValues, "never"),
		)
	}}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.BaseCurrency != "EUR" || got.OpenAIKey != "" {
		t.Fatalf("got %+v", got)
	}
	for name, want := range map[string]string{"plan.q.a": "1", "plan.q.b": ""} {
		got, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
			value, ok, err := kernel.Value(r, kernel.SettingValues, name)
			if ok != (want != "") {
				t.Errorf("value %q: present %v", name, ok)
			}
			return value, err
		})
		if err != nil || got != want {
			t.Errorf("value %q: got %q, %v", name, got, err)
		}
	}
}

// TestConcurrentCommandsLoseNothing runs commands, outside writes and queries at once and checks
// the result adds up. Each command moves one letter from one record to the other.
func TestConcurrentCommandsLoseNothing(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, category("a", ""), category("b", ""))
	const workers, each = 8, 25
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for range each {
				if _, err := f.Do(t.Context(), kernel.Command{Name: "test.both", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					for _, id := range []string{"a", "b"} {
						record, err := kernel.Require(tx, kernel.Categories, id)
						if err != nil {
							return err
						}
						record.Name += "x"
						if err := kernel.Put(tx, kernel.Categories, record); err != nil {
							return err
						}
					}
					return nil
				}}); err != nil {
					t.Error(err)
				}
				_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
					all, err := kernel.List(r, kernel.Categories)
					if err == nil && all[0].Name != all[1].Name {
						t.Error("a query saw half a command")
					}
					return 0, err
				})
				if err != nil && !errors.Is(err, kernel.ErrBusy) {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	for _, record := range kerneltest.All(t, f, kernel.Categories) {
		if len(record.Name) != workers*each {
			t.Errorf("record %s has %d updates, want %d", record.ID, len(record.Name), workers*each)
		}
	}
}

// countingStore counts how often a table is read in full.
type countingStore struct {
	*kerneltest.Store
	lists map[string]int
}

func (s *countingStore) List(ctx context.Context, at kernel.Version, table string) ([]kernel.Record, error) {
	s.lists[table]++
	return s.Store.List(ctx, at, table)
}

func TestUnchangedTablesAreReadOnce(t *testing.T) {
	counting := &countingStore{lists: make(map[string]int)}
	f := kerneltest.New(t, func(c *kernel.Config) {
		counting.Store = c.Storage.(*kerneltest.Store)
		c.Storage = counting
	})
	kerneltest.Seed(t, f, kernel.Categories, category("a", "A"))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "x", Name: "Checking"})
	for i := range 3 {
		if _, err := f.Do(t.Context(), put("test.put", category("a", string(rune('b'+i))))); err != nil {
			t.Fatal(err)
		}
		kerneltest.All(t, f, kernel.Accounts)
		if got := kerneltest.All(t, f, kernel.Categories)[0].Name; got != string(rune('b'+i)) {
			t.Fatalf("round %d: a stale category was served: %q", i, got)
		}
	}
	if counting.lists["accounts"] != 1 || counting.lists["categories"] != 3 {
		t.Errorf("reads: %v, want accounts once and categories after each change", counting.lists)
	}
	f.Store.Write(t, "accounts", "x", domain.Account{ID: "x", Name: "Renamed"})
	if got := kerneltest.All(t, f, kernel.Accounts)[0].Name; got != "Renamed" {
		t.Errorf("an outside write was hidden by the cache: %q", got)
	}
}

func TestProblemsAndLookups(t *testing.T) {
	var problems kernel.Problems
	if problems.Err() != nil {
		t.Fatal("no problems is not an error")
	}
	problems.Add("name", "test.problem.name", 3)
	err := problems.Err()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || !errors.Is(err, kernel.ErrInvalid) || errors.Is(err, kernel.ErrConflict) || err.Error() == "" {
		t.Fatalf("got %v", err)
	}
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "A"))
	byID, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (map[string]domain.Category, error) {
		return kernel.ByID(r, kernel.Categories)
	})
	if err != nil || byID["a"].Name != "A" || len(byID) != 1 {
		t.Fatalf("got %v, %v", byID, err)
	}
	_, err = f.Do(t.Context(), kernel.Command{Name: "test.tx", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if !tx.Now().Equal(kerneltest.Now) || !tx.Today().Equal(f.Today()) || tx.Actor() != f.Actor() {
			t.Error("a plan sees a different time or member than the kernel")
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDamagedRecordsAreErrors(t *testing.T) {
	f := kerneltest.New(t)
	f.Unreadable("categories holds a damaged record on purpose")
	f.Store.Write(t, "categories", "a", []int{1})
	reads := map[string]func(kernel.Reader) error{
		"list":  func(r kernel.Reader) error { _, err := kernel.List(r, kernel.Categories); return err },
		"get":   func(r kernel.Reader) error { _, _, err := kernel.Get(r, kernel.Categories, "a"); return err },
		"by id": func(r kernel.Reader) error { _, err := kernel.ByID(r, kernel.Categories); return err },
	}
	for name, read := range reads {
		if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) { return struct{}{}, read(r) }); err == nil {
			t.Errorf("%s: a damaged record was read as a valid one", name)
		}
	}
}
