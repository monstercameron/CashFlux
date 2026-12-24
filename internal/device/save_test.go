// SPDX-License-Identifier: MIT

package device_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/store"
)

func (f *fixture) cursor(t *testing.T) uint64 {
	t.Helper()
	at, err := f.app.Store().ChangeCursor()
	ok(t, err)
	return at
}

// save saves and returns how many changes the store still keeps for others.
func (f *fixture) save(t *testing.T, from uint64) int {
	t.Helper()
	if saved, err := f.Save(t.Context()); err != nil || !saved {
		t.Fatalf("saved: %v, %v", saved, err)
	}
	if _, _, err := f.app.Store().ChangesSince(from); !errors.Is(err, store.ErrCaptureExpired) {
		t.Fatalf("a reader from before the save gets %v and does not know that changes are gone", err)
	}
	_, left, err := f.app.Store().ChangesSince(f.cursor(t))
	ok(t, err)
	return len(left)
}

// However long the app is open, only what is not saved yet stays in the journal (#694).
func TestSavingReleasesTheJournal(t *testing.T) {
	const commands, between, most = 1000, 50, 4 * 50
	f := home(t)
	host, err := apphost.New(f.app, apphost.Options{})
	ok(t, err)
	add := func(i int) kernel.Receipt {
		t.Helper()
		receipt, err := host.Tasks.Add(t.Context(), tasks.Draft{ID: fmt.Sprint("task-", i), Fields: tasks.Fields{Title: fmt.Sprint("Task ", i)}})
		ok(t, err)
		return receipt
	}
	before := f.cursor(t) - 1
	f.save(t, before)
	saved, transactions := f.cursor(t), len(f.app.Transactions())
	for i := 1; i < commands; i++ {
		add(i)
		if i%between != 0 {
			continue
		}
		_, waiting, err := f.app.Store().ChangesSince(saved)
		ok(t, err)
		if len(waiting) == 0 || len(waiting) > most {
			t.Fatalf("after %d commands %d changes wait to be saved", i, len(waiting))
		}
		if i == commands/2 { // nothing is released, and the next save has it all
			f.drawer.fails = device.ErrNoRoom
			refused(t, failed(f.Save(t.Context())), ": settings.problem.noRoom")
			f.drawer.fails = nil
			if _, still, err := f.app.Store().ChangesSince(saved); err != nil || len(still) != len(waiting) {
				t.Fatalf("a save that failed leaves %d of %d changes, %v", len(still), len(waiting), err)
			}
		}
		if left := f.save(t, saved); left != 0 {
			t.Fatalf("%d changes stay after a save", left)
		}
		saved = f.cursor(t)
	}
	last := add(commands)
	f.drawer.fails = device.ErrRefused
	refused(t, failed(f.Save(t.Context())), ": "+device.ProblemRefused)
	f.drawer.fails = nil
	f.save(t, saved)
	if !strings.Contains(f.drawer.values["cashflux:dataset"], "Task 1000") {
		t.Fatal("the last command is not on the device")
	}
	if _, err := host.Kernel.Undo(t.Context(), last); err != nil {
		t.Fatalf("undo after saving: %v", err)
	}
	f.save(t, saved)
	if got := f.app.Tasks(); len(got) != commands-1 || len(f.app.Transactions()) != transactions {
		t.Errorf("%d tasks and %d transactions, want %d and %d", len(got), len(f.app.Transactions()), commands-1, transactions)
	}
}

// Save says which of three things happened: it is saved, there was nothing to save, or why not.
func TestSaveSaysWhatHappened(t *testing.T) {
	f := home(t)
	f.drawer.fails = device.ErrElsewhere
	refused(t, failed(f.Save(t.Context())), ": "+device.ProblemElsewhere)
	broken := errors.New("broken")
	f.drawer.fails = broken
	if saved, err := f.Save(t.Context()); saved || !errors.Is(err, broken) {
		t.Errorf("got %v, %v", saved, err)
	}
	f.drawer.fails = nil
	for i, want := range []bool{true, false} {
		if saved, err := f.Save(t.Context()); err != nil || saved != want {
			t.Errorf("save %d: got %v, %v", i, saved, err)
		}
	}
	if raw := f.drawer.values["cashflux:dataset"]; !strings.Contains(raw, "Bread") || strings.Contains(raw, "secret-openai") {
		t.Error("the household is not saved, or with the key of the AI service")
	}
	ok(t, f.app.PutAccount(account("later")))
	if saved, err := f.Save(t.Context()); err != nil || !saved || !strings.Contains(f.drawer.values["cashflux:dataset"], "later") {
		t.Errorf("a later change: got %v, %v", saved, err)
	}
}

// recorder is a Drawer that can keep changes by themselves.
type recorder struct {
	device.Drawer
	whole bool // it needs the whole household
	fails error
	added []store.RecordChange
}

func (r *recorder) Add(changes []store.RecordChange) (bool, error) {
	if r.whole || r.fails != nil {
		return false, r.fails
	}
	r.added = append(r.added, changes...)
	return true, nil
}

// Only the changes are written where that is possible, and nothing is lost where it is not.
func TestSaveWritesOnlyTheChanges(t *testing.T) {
	f := home(t)
	to := &recorder{Drawer: f.drawer, whole: true}
	d := device.New(f.app, device.Options{Drawer: to})
	save := func(want bool) {
		t.Helper()
		if saved, err := d.Save(t.Context()); err != nil || saved != want {
			t.Fatalf("saved: %v, %v", saved, err)
		}
	}
	save(true)
	whole := f.drawer.values["cashflux:dataset"]
	if whole == "" {
		t.Fatal("the household is not saved")
	}
	to.whole = false
	ok(t, f.app.PutAccount(account("later")))
	to.fails = device.ErrNoRoom
	refused(t, failed(d.Save(t.Context())), ": settings.problem.noRoom")
	to.fails = nil
	save(true)
	if len(to.added) == 0 || !strings.Contains(string(to.added[0].After), "later") || f.drawer.values["cashflux:dataset"] != whole {
		t.Errorf("added %d changes", len(to.added))
	}
	save(false)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.Save(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("a save that was given up: %v", err)
	}
	// Somebody else released the changes, so nobody can say what they were.
	ok(t, f.app.PutAccount(account("other")))
	ok(t, f.app.Store().PruneChanges(f.cursor(t)))
	save(true)
	if !strings.Contains(f.drawer.values["cashflux:dataset"], "other") {
		t.Error("a change is lost")
	}
}
