// SPDX-License-Identifier: MIT

package kernel_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

type steps = func(ctx context.Context, tx *kernel.Tx) error

func outer(needs kernel.Access) kernel.Command {
	return kernel.Command{Name: "test.together", Needs: needs}
}

func names(t *testing.T, f *kerneltest.Fixture) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, c := range kerneltest.All(t, f, kernel.Categories) {
		out[c.ID] = c.Name
	}
	return out
}

func TestTogetherIsOneCommand(t *testing.T) {
	var seen []kernel.Receipt
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Observers = []kernel.Observer{observer(func(_ context.Context, r kernel.Receipt) { seen = append(seen, r) })}
	})
	say := func(code string, cmd kernel.Command) kernel.Command {
		plan := cmd.Plan
		cmd.Plan = func(tx *kernel.Tx) error { tx.Notify(code); return plan(tx) }
		return cmd
	}
	var first, second kernel.Receipt
	receipt, err := f.Together(t.Context(), outer(kernel.EditRecords), func(ctx context.Context, tx *kernel.Tx) (err error) {
		if first, err = f.Do(ctx, say("test.one", put("test.put", category("a", "A"), category("b", "B")))); err != nil {
			return err
		}
		tx.Notify("test.between")
		if second, err = f.Do(ctx, say("test.two", rename("a", func(old string) string { return old + "+" }))); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Categories, category("c", "C"))
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(t, f), map[string]string{"a": "A+", "b": "B", "c": "C"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v: a command has to see what came before it", got, want)
	}
	if len(seen) != 1 || seen[0].Command != "test.together" || len(seen[0].Changes) != 3 {
		t.Fatalf("observers got %+v, want one receipt", seen)
	}
	if want := []kernel.Notice{{Code: "test.one"}, {Code: "test.between"}, {Code: "test.two"}}; !reflect.DeepEqual(receipt.Notices, want) {
		t.Fatalf("got notices %v, want %v", receipt.Notices, want)
	}
	if len(first.Changes) != 2 || len(second.Changes) != 1 || string(second.Changes[0].Before) == "" || second.Notices[0].Code != "test.two" || second.EntryID != "" {
		t.Fatalf("the parts say %+v and %+v", first, second)
	}
	history := kerneltest.All(t, f, kernel.History)
	if len(history) != 1 || history[0].Command != "test.together" || history[0].ID != receipt.EntryID {
		t.Fatalf("got %+v, want one entry", history)
	}
	if _, err := f.Undo(t.Context(), first); !errors.Is(err, kernel.ErrInternal) {
		t.Fatalf("undoing a part: got %v, want ErrInternal", err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || len(names(t, f)) != 0 {
		t.Fatalf("one undo has to take back all of it: %v, %v", err, names(t, f))
	}
}

func TestTogetherIsAllOrNothing(t *testing.T) {
	refused := errors.New("no")
	halfway := kernel.Command{Name: "test.halfway", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return errors.Join(kernel.Put(tx, kernel.Categories, category("half", "Half")), refused)
	}}
	for name, test := range map[string]struct {
		do   func(f *kerneltest.Fixture) steps
		want error
	}{
		"a command failed": {func(f *kerneltest.Fixture) steps {
			return func(ctx context.Context, _ *kernel.Tx) error {
				_, _ = f.Do(ctx, put("test.put", category("a", "A")))
				_, err := f.Do(ctx, halfway)
				return err
			}
		}, refused},
		"nobody looked at the error": {func(f *kerneltest.Fixture) steps {
			return func(ctx context.Context, _ *kernel.Tx) error {
				_, _ = f.Do(ctx, halfway)
				if _, err := f.Do(ctx, put("test.put", category("a", "A"))); !errors.Is(err, refused) {
					return errors.New("a command ran after the failure")
				}
				return nil
			}
		}, refused},
		"the function refused": {func(f *kerneltest.Fixture) steps {
			return func(ctx context.Context, _ *kernel.Tx) error {
				_, _ = f.Do(ctx, put("test.put", category("a", "A")))
				return refused
			}
		}, refused},
		"the function panicked": {func(f *kerneltest.Fixture) steps {
			return func(ctx context.Context, _ *kernel.Tx) error {
				_, _ = f.Do(ctx, put("test.put", category("a", "A")))
				panic("faulty")
			}
		}, kernel.ErrInternal},
		"a command without a plan": {func(f *kerneltest.Fixture) steps {
			return func(ctx context.Context, _ *kernel.Tx) error {
				_, _ = f.Do(ctx, kernel.Command{Name: "test.x", Needs: kernel.EditRecords})
				return nil
			}
		}, kernel.ErrInternal},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			if _, err := f.Together(t.Context(), outer(kernel.EditRecords), test.do(f)); !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
			if got := names(t, f); len(got) != 0 || len(entries(t, f)) != 0 {
				t.Fatalf("something was written: %v", got)
			}
		})
	}
}

// Undoing takes what the strictest of the commands took, now and later from the history.
func TestTogetherNeedsTheStrictestAccess(t *testing.T) {
	own := kernel.Command{Name: "test.own", Needs: kernel.EditOwn, Plan: func(*kernel.Tx) error { return nil }}
	members := kernel.Command{Name: "test.members", Needs: kernel.ManageMembers, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Members, domain.Member{ID: "kim", Name: "Kim"})
	}}
	for name, test := range map[string]struct {
		outer       kernel.Access
		parts       []kernel.Command
		role, other domain.MemberRole // who may run it, and who may not undo it
	}{
		"records in one's own":  {kernel.EditOwn, []kernel.Command{own, put("test.put", category("a", "A")), own}, domain.RoleAdmin, domain.RoleViewer},
		"members among records": {kernel.EditRecords, []kernel.Command{members, put("test.put", category("a", "A"))}, domain.RoleOwner, domain.RoleAdmin},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			do := func(ctx context.Context, _ *kernel.Tx) error {
				for _, part := range test.parts {
					_, _ = f.Do(ctx, part)
				}
				return nil
			}
			f.Identity.Become(test.other)
			if _, err := f.Together(t.Context(), outer(test.outer), do); !errors.Is(err, kernel.ErrForbidden) || len(entries(t, f)) != 0 {
				t.Fatalf("got %v, want ErrForbidden for all of it", err)
			}
			f.Identity.Become(test.role)
			receipt, err := f.Together(t.Context(), outer(test.outer), do)
			if err != nil {
				t.Fatal(err)
			}
			f.Identity.Become(test.other)
			if _, err := f.Undo(t.Context(), receipt); !errors.Is(err, kernel.ErrForbidden) {
				t.Fatalf("undo from the message: got %v, want ErrForbidden", err)
			}
			agree := func(*kernel.Tx, kernel.Reversal) error { return nil }
			if _, err := f.Reverse(t.Context(), receipt.EntryID, agree); !errors.Is(err, kernel.ErrForbidden) {
				t.Fatalf("undo from the history: got %v, want ErrForbidden", err)
			}
			f.Identity.Become(test.role)
			if _, err := f.Reverse(t.Context(), receipt.EntryID, agree); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWhatCannotBePartOfTogether(t *testing.T) {
	f := kerneltest.New(t)
	seen, err := f.Do(t.Context(), put("test.put", category("old", "Old")))
	if err != nil {
		t.Fatal(err)
	}
	undone, err := f.Undo(t.Context(), seen)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := f.Do(t.Context(), put("test.put", category("kept", "Kept")))
	if err != nil {
		t.Fatal(err)
	}
	looks, err := f.Do(t.Context(), kernel.Command{Name: "test.look", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Conversations, domain.Conversation{ID: "talk"})
	}})
	if err != nil || looks.EntryID != "" {
		t.Fatalf("got %+v, %v, want a receipt without an entry", looks, err)
	}
	final := put("test.final", category("a", "A"))
	final.Final = "test.noWayBack"
	before := len(entries(t, f))
	for name, do := range map[string]steps{
		"final":           func(ctx context.Context, _ *kernel.Tx) error { _, _ = f.Do(ctx, final); return nil },
		"undo":            func(ctx context.Context, _ *kernel.Tx) error { _, _ = f.Undo(ctx, kept); return nil },
		"undo of a look":  func(ctx context.Context, _ *kernel.Tx) error { _, _ = f.Undo(ctx, looks); return nil },
		"redo":            func(ctx context.Context, _ *kernel.Tx) error { _, _ = f.Undo(ctx, undone); return nil },
		"undo of history": func(ctx context.Context, _ *kernel.Tx) error { _, _ = f.Reverse(ctx, kept.EntryID, nil); return nil },
		"together": func(ctx context.Context, _ *kernel.Tx) error {
			_, _ = f.Together(ctx, outer(kernel.EditRecords), func(ctx context.Context, _ *kernel.Tx) error {
				_, err := f.Do(ctx, put("test.put", category("a", "A")))
				return err
			})
			return nil
		},
		"a command in a command": func(ctx context.Context, _ *kernel.Tx) error {
			_, _ = f.Do(ctx, kernel.Command{Name: "test.nest", Needs: kernel.EditRecords, Plan: func(*kernel.Tx) error {
				_, _ = f.Do(ctx, put("test.put", category("a", "A")))
				return nil
			}})
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.Together(t.Context(), outer(kernel.EditRecords), do)
			if !errors.Is(err, kernel.ErrInternal) {
				t.Fatalf("got %v, want ErrInternal", err)
			}
			if got := names(t, f); len(got) != 1 || len(entries(t, f)) != before {
				t.Fatalf("something was written: %v", got)
			}
		})
	}
	with := outer(kernel.EditRecords)
	with.Plan = func(*kernel.Tx) error { return nil }
	for name, call := range map[string]func() (kernel.Receipt, error){
		"a plan": func() (kernel.Receipt, error) {
			return f.Together(t.Context(), with, func(context.Context, *kernel.Tx) error { return nil })
		},
		"no function": func() (kernel.Receipt, error) { return f.Together(t.Context(), outer(kernel.EditRecords), nil) },
	} {
		if _, err := call(); !errors.Is(err, kernel.ErrInternal) {
			t.Errorf("%s: got %v, want ErrInternal", name, err)
		}
	}
}

// The context is only good while the function runs.
func TestTogetherEndsWithItsFunction(t *testing.T) {
	var f *kerneltest.Fixture
	var kept context.Context
	tried := map[string]error{}
	try := func(where string) func(*kernel.Tx) error {
		return func(*kernel.Tx) error {
			_, tried[where] = f.Do(kept, put("test.late", category("late", "Late")))
			return nil
		}
	}
	f = kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = []kernel.Hook{{Name: "test.reaction", Tables: []string{"categories"}, Run: try("reaction")}}
		c.Invariants = []kernel.Hook{{Name: "test.invariant", Tables: []string{"categories"}, Run: try("invariant")}}
		c.Observers = []kernel.Observer{observer(func(context.Context, kernel.Receipt) { _ = try("observer")(nil) })}
	})
	if _, err := f.Together(t.Context(), outer(kernel.EditRecords), func(ctx context.Context, _ *kernel.Tx) error {
		kept = ctx
		_, err := f.Do(ctx, put("test.put", category("a", "A")))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); _ = try("goroutine")(nil) }()
	<-done
	for _, where := range []string{"reaction", "invariant", "observer", "goroutine"} {
		if err := tried[where]; !errors.Is(err, kernel.ErrInternal) {
			t.Errorf("%s: got %v, want ErrInternal", where, err)
		}
	}
	if got := names(t, f); len(got) != 1 {
		t.Fatalf("something was written: %v", got)
	}
}

// Together with a kernel of another household is refused like any command inside another.
func TestTogetherIsForOneKernel(t *testing.T) {
	f, other := kerneltest.New(t), kerneltest.New(t)
	_, err := f.Together(t.Context(), outer(kernel.EditRecords), func(ctx context.Context, _ *kernel.Tx) error {
		_, err := other.Do(ctx, put("test.put", category("a", "A")))
		return err
	})
	if !errors.Is(err, kernel.ErrInternal) || len(names(t, other)) != 0 {
		t.Fatalf("got %v, want ErrInternal", err)
	}
}

func TestTogetherStartsFromNothingWhenTheDataMoves(t *testing.T) {
	for _, swallow := range []bool{false, true} {
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Categories, category("a", "A"))
		f.Store.BeforeCommit(func() { f.Store.Write(t, "categories", "a", category("a", "A-other")) })
		runs := 0
		receipt, err := f.Together(t.Context(), outer(kernel.EditOwn), func(ctx context.Context, tx *kernel.Tx) error {
			runs++
			tx.Notify("test.run", runs)
			if runs == 1 {
				// Only the first attempt needs the owner and makes this member.
				if _, err := f.Do(ctx, kernel.Command{Name: "test.first", Needs: kernel.ManageMembers, Plan: func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.Members, domain.Member{ID: "ghost", Name: "Ghost"})
				}}); err != nil {
					return err
				}
			}
			_, err := f.Do(ctx, rename("a", func(old string) string { return old + "-mine" }))
			if swallow {
				return nil
			}
			return err
		})
		if err != nil || runs != 2 {
			t.Fatalf("got %v after %d runs, want 2", err, runs)
		}
		if got := names(t, f)["a"]; got != "A-other-mine" {
			t.Fatalf("got %q", got)
		}
		if members := kerneltest.All(t, f, kernel.Members); len(members) != 0 {
			t.Fatalf("the first attempt left %+v", members)
		}
		if len(receipt.Notices) != 1 || receipt.Notices[0].Args[0] != 2 {
			t.Fatalf("the first attempt left notices: %v", receipt.Notices)
		}
		f.Identity.Become(domain.RoleAdmin)
		if _, err := f.Undo(t.Context(), receipt); err != nil {
			t.Fatalf("the first attempt left its access: %v", err)
		}
	}
}

// Data that moves while a command of the series reads it starts the whole series over, also when
// nobody looked at the error.
func TestTogetherStartsOverWhenACommandIsStale(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "A"))
	runs := 0
	_, err := f.Together(t.Context(), outer(kernel.EditRecords), func(ctx context.Context, _ *kernel.Tx) error {
		if runs++; runs == 1 {
			f.Store.Write(t, "categories", "a", category("a", "A-other"))
		}
		_, _ = f.Do(ctx, rename("a", func(old string) string { return old + "-mine" }))
		return nil
	})
	if got := names(t, f)["a"]; err != nil || runs != 2 || got != "A-other-mine" {
		t.Fatalf("got %q, %v after %d runs", got, err, runs)
	}
}

func TestTogetherQueryReadsStagedRecordsAndRefusesInsidePlan(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Categories, category("a", "Before"))
	// Inside Together, Query sees staged changes and staged stamps from earlier steps.
	if _, err := f.Together(t.Context(), outer(kernel.EditRecords), func(ctx context.Context, _ *kernel.Tx) error {
		if _, err := f.Do(ctx, rename("a", func(string) string { return "Staged" })); err != nil {
			return err
		}
		got, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (string, error) {
			c, err := kernel.Require(r, kernel.Categories, "a")
			return c.Name, err
		})
		if err != nil {
			return err
		}
		if got != "Staged" {
			t.Fatalf("Query inside Together saw %q, want %q", got, "Staged")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Inside a command Plan, calling Query with tx.Context() is refused with ErrInternal.
	_, err := f.Do(t.Context(), kernel.Command{Name: "test.bad-query", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Query(tx.Context(), f.Kernel, func(r kernel.Reader) (string, error) { return "", nil })
		return err
	}})
	if !errors.Is(err, kernel.ErrInternal) {
		t.Fatalf("Query inside Plan: got %v, want ErrInternal", err)
	}
}
