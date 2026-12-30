// SPDX-License-Identifier: MIT

package keep_test

import (
	"context"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

var errDamaged = errors.New("damaged")

// closedByPasscode is a household as early versions encrypted it.
const closedByPasscode = cryptobox.EnvelopeMarker + "{}"

// disk is a device that two windows share.
type disk struct {
	mu      sync.Mutex
	values  map[string]string
	damaged map[string]bool
	why     error  // of the damaged records, or nil for errDamaged
	fails   error  // of the next writes
	unread  error  // of all reads
	during  func() // runs once inside the next write, before it compares
	reading func() // runs once inside the next read
	writes  int
}

func newDisk() *disk { return &disk{values: map[string]string{}, damaged: map[string]bool{}} }

func (d *disk) Read(ctx context.Context, names, prefixes []string) (keep.Contents, error) {
	if run := d.reading; run != nil {
		d.reading = nil
		run()
	}
	if err := ctx.Err(); err != nil {
		return keep.Contents{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	out := keep.Contents{Values: map[string]string{}, Errors: map[string]error{}, Source: maps.Clone(d.values)}
	raw := maps.Clone(d.values)
	out.Stored = func(name string) (string, bool) { value, ok := raw[name]; return "locked:" + value, ok }
	for name, value := range d.values {
		if !slices.Contains(names, name) && !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
			continue
		}
		if d.damaged[name] {
			if out.Errors[name] = d.why; d.why == nil {
				out.Errors[name] = errDamaged
			}
			continue
		}
		out.Values[name] = value
	}
	return out, d.unread
}

func (d *disk) Write(_ context.Context, values, expected map[string]string) error {
	return d.write(values, func() bool {
		for name, want := range expected {
			if d.values[name] != want {
				return false
			}
		}
		return true
	})
}

func (d *disk) Repair(_ context.Context, values map[string]string, read keep.Contents, same []string) error {
	return d.write(values, func() bool {
		for _, name := range same {
			if d.values[name] != read.Source.(map[string]string)[name] {
				return false
			}
		}
		return true
	})
}

func (d *disk) write(values map[string]string, unchanged func() bool) error {
	if run := d.during; run != nil {
		d.during = nil
		run()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fails != nil {
		return d.fails
	}
	if !unchanged() {
		return keep.ErrChanged
	}
	d.writes++
	for name, value := range values {
		if d.values[name] = value; value == "" {
			delete(d.values, name)
		}
		delete(d.damaged, name)
	}
	return nil
}

// clock runs what is planned when a test says so.
type clock struct {
	now     time.Time
	planned func()
	wait    time.Duration
}

func (c *clock) after(wait time.Duration, f func()) func() {
	c.planned, c.wait = f, wait
	return func() { c.planned = nil }
}

// ring runs what is planned.
func (c *clock) ring(t *testing.T) {
	t.Helper()
	if c.planned == nil {
		t.Fatal("no save is planned")
	}
	f := c.planned
	c.planned, c.now = nil, c.now.Add(c.wait)
	f()
}

type window struct {
	*keep.Keeper
	app   *appstate.App
	home  *device.Device
	place *keep.Place
	clock *clock
	told  []settings.SavingStatus
	heard int                   // how often a change was saved
	again func(context.Context) // the work that the app does by itself, or nil
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// closed is a window before it opens the household.
func closed(t *testing.T, d *disk) *window {
	t.Helper()
	return closedOn(t, keep.NewPlace(d, nil))
}

func closedOn(t *testing.T, place *keep.Place) *window {
	t.Helper()
	return closedUntil(t, place, nil)
}

// closedUntil is closedOn for a window that may write once ready returns.
func closedUntil(t *testing.T, place *keep.Place, ready func(context.Context) error) *window {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	t.Cleanup(func() { _ = app.Store().Close() })
	w := &window{app: app, place: place, clock: &clock{now: time.Unix(0, 0)}}
	w.Keeper = keep.New(w.place, keep.Options{After: w.clock.after, Now: func() time.Time { return w.clock.now }, Tell: func(s settings.SavingStatus) { w.told = append(w.told, s) },
		Saved: func() { w.heard++ }, Ready: ready,
		Again: func(ctx context.Context) {
			if w.again != nil {
				w.again(ctx)
			}
		}})
	w.home = device.New(app, device.Options{Drawer: w.place, Observers: []kernel.Observer{w.Keeper}, AI: service{},
		Lasting: func(context.Context, bool) (settings.Permission, error) { return settings.PermissionOff, nil },
		Outside: func(context.Context, bool) (settings.Permission, error) { return settings.PermissionOn, nil }})
	return w
}

func (w *window) open(t *testing.T) error {
	t.Helper()
	_, err := w.Open(t.Context(), w.home)
	return err
}

func open(t *testing.T, d *disk) *window {
	t.Helper()
	w := closed(t, d)
	ok(t, w.open(t))
	return w
}

// decided goes on after an Open that asked, because err says that saved changes are missing.
func (w *window) decided(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, keep.ErrMissing) {
		t.Fatalf("Open = %v, want that something is missing", err)
	}
	ok(t, w.OpenRest(t.Context()))
}

// change adds an event, as a command does.
func (w *window) change(t *testing.T, name string) {
	t.Helper()
	w.quietly(t, name)
	w.Committed(t.Context(), kernel.Receipt{Command: "events.add"})
}

// quietly adds an event without telling anybody.
func (w *window) quietly(t *testing.T, name string) {
	t.Helper()
	at := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	ok(t, w.app.Store().PutEvent(domain.Event{ID: name, Name: name, Start: at, CreatedAt: at}))
}

func names(events []domain.Event) string {
	var out []string
	for _, event := range events {
		out = append(out, event.Name)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func (w *window) shows(t *testing.T, want string) {
	t.Helper()
	ds, err := w.app.Store().Snapshot()
	ok(t, err)
	if got := names(ds.Events); got != want {
		t.Errorf("the window shows %q, want %q", got, want)
	}
}

// holds compares what a window that opens now would show.
func (d *disk) holds(t *testing.T, want string) {
	t.Helper()
	seen, err := keep.NewPlace(d, nil).Read(t.Context())
	ok(t, err)
	ds := store.EmptyDataset()
	if seen.Dataset != nil {
		ds, err = store.Import(seen.Dataset)
		ok(t, err)
	}
	if got := names(ds.Events); got != want {
		t.Errorf("the device holds %q, want %q", got, want)
	}
}

func (w *window) is(t *testing.T, want settings.SavingStatus) {
	t.Helper()
	if got := w.Status(); got != want {
		t.Errorf("Status = %+v, want %+v", got, want)
	}
}

func TestSeveralChangesMakeOneSave(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	before := d.writes
	w.change(t, "one")
	w.change(t, "two")
	if d.writes != before {
		t.Fatal("it saves inside the command")
	}
	writing := make(chan struct{})
	d.during = func() { close(writing) }
	if !w.Leave() {
		t.Fatal("the window may close without a warning")
	}
	<-writing                  // the save that Leave started has its turn
	ok(t, w.Save(t.Context())) // and this one waits until that is through
	if d.writes != before+1 {
		t.Errorf("%d saves, want one", d.writes-before)
	}
	d.holds(t, "one two")
	if w.Leave() || len(w.told) > 1 {
		t.Errorf("all is well, and it says %+v", w.told)
	}
	// Somebody who goes on and on is saved as well.
	w.clock.now = w.clock.now.Add(time.Minute)
	w.change(t, "three")
	w.clock.now = w.clock.now.Add(1900 * time.Millisecond)
	w.change(t, "four")
	if w.clock.wait != 100*time.Millisecond {
		t.Errorf("the save waits %v after 1.9 s of changes", w.clock.wait)
	}
}

func TestAChangeDuringASaveIsSavedNext(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	w.change(t, "one")
	d.during = func() { w.change(t, "two") }
	w.clock.ring(t)
	d.holds(t, "one")
	if got := w.Status().Unsaved; got != 1 {
		t.Errorf("%d changes count as unsaved, want 1", got)
	}
	w.clock.ring(t)
	d.holds(t, "one two")
	w.is(t, settings.SavingStatus{Copied: false})
}

func TestAFailedSaveIsTriedAgain(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	for _, test := range []struct {
		err  error
		want settings.Trouble
	}{{keep.ErrFull, settings.TroubleNoRoom}, {keep.ErrRefused, settings.TroubleRefused}, {keep.ErrLocked, settings.TroubleLocked}, {errDamaged, settings.TroubleOther}} {
		w.change(t, string(test.want))
		d.fails = test.err
		if w.clock.planned == nil {
			t.Fatal("no save is planned")
		}
		w.clock.ring(t)
		if got := w.Status(); got.State != settings.SavingFails || got.Trouble != test.want || got.Unsaved != 1 {
			t.Errorf("%v: %+v", test.err, got)
		}
		first := w.clock.wait
		w.clock.ring(t)
		if w.clock.wait <= first {
			t.Errorf("the second try waits %v, the first %v", w.clock.wait, first)
		}
		w.change(t, "more")
		d.fails = nil
		w.clock.ring(t)
		w.is(t, settings.SavingStatus{})
		if last := w.told[len(w.told)-1]; last.State != settings.SavingQuiet {
			t.Errorf("the message stays: %+v", last)
		}
	}
	d.fails = errDamaged
	w.change(t, "last")
	for range 20 {
		w.clock.ring(t)
	}
	if w.clock.wait > time.Minute {
		t.Errorf("it waits %v", w.clock.wait)
	}
}

func TestAWindowFollows(t *testing.T) {
	d := newDisk()
	one, two := open(t, d), open(t, d)
	one.change(t, "one")
	one.clock.ring(t)
	ok(t, two.Elsewhere(t.Context()))
	two.shows(t, "one")
	if two.clock.planned != nil {
		t.Error("a window that follows saves what it has just read")
	}
	two.change(t, "two")
	two.clock.ring(t)
	ok(t, one.Elsewhere(t.Context()))
	one.shows(t, "one two")
	d.holds(t, "one two")
	if len(one.told)+len(two.told) > 2 { // each says once that it has opened
		t.Errorf("the windows say %v and %v", one.told, two.told)
	}
	// Its own save is announced as well and changes nothing.
	ok(t, two.Elsewhere(t.Context()))
	two.shows(t, "one two")
}

func TestAWindowWithChangesStops(t *testing.T) {
	for name, meet := range map[string]func(*testing.T, *window) error{
		"when it hears of it": func(t *testing.T, w *window) error { return w.Elsewhere(t.Context()) },
		"when it saves":       func(t *testing.T, w *window) error { return w.Save(t.Context()) },
	} {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			one, two := open(t, d), open(t, d)
			one.change(t, "one")
			two.change(t, "two")
			two.change(t, "too")
			one.clock.ring(t)
			if err := meet(t, two); !errors.Is(err, keep.ErrUnsaved) {
				t.Fatalf("it goes on: %v", err)
			}
			two.is(t, settings.SavingStatus{State: settings.SavingStopped, Unsaved: 2})
			two.change(t, "three")
			if two.clock.planned != nil {
				t.Fatal("it saves again")
			}
			if err := two.Save(t.Context()); !errors.Is(err, keep.ErrUnsaved) {
				t.Errorf("Save = %v", err)
			}
			ok(t, two.Elsewhere(t.Context()))
			d.holds(t, "one")

			if err := two.OpenSaved(t.Context(), false); !errors.Is(err, keep.ErrUnsaved) {
				t.Errorf("without a copy: %v", err)
			}
			d.unread = errDamaged // a copy does not need the device
			file, through, err := two.Copy(t.Context())
			ok(t, err)
			d.unread = nil
			ds, err := store.Import(file.Data)
			ok(t, err)
			if got := names(ds.Events); got != "three too two" {
				t.Errorf("the copy has %q", got)
			}
			two.Copied(through)
			two.is(t, settings.SavingStatus{State: settings.SavingStopped, Unsaved: 3, Copied: true})
			two.change(t, "four")
			if err := two.OpenSaved(t.Context(), false); !errors.Is(err, keep.ErrUnsaved) {
				t.Errorf("the copy lacks a change: %v", err)
			}
			ok(t, two.OpenSaved(t.Context(), true))
			two.shows(t, "one")
			two.is(t, settings.SavingStatus{Copied: true})
			two.change(t, "five")
			two.clock.ring(t)
			d.holds(t, "five one")
		})
	}
}

// What no command has done is saved and guarded all the same.
func TestAChangeWithoutACommandIsNotLost(t *testing.T) {
	d := newDisk()
	one, two := open(t, d), open(t, d)
	two.quietly(t, "own")
	one.change(t, "one")
	one.clock.ring(t)
	if err := two.Elsewhere(t.Context()); !errors.Is(err, keep.ErrUnsaved) {
		t.Fatalf("it follows: %v", err)
	}
	two.is(t, settings.SavingStatus{State: settings.SavingStopped, Unsaved: 1, Copied: true})
}

func TestTheOtherWindowDeletesEverything(t *testing.T) {
	d := newDisk()
	one, two := open(t, d), open(t, d)
	one.change(t, "one")
	one.clock.ring(t)
	ok(t, two.Elsewhere(t.Context()))
	ok(t, one.place.Set(map[string]string{saved.DatasetKey: ""}))
	if err := two.Elsewhere(t.Context()); !errors.Is(err, keep.ErrGone) {
		t.Fatalf("Elsewhere = %v, want ErrGone", err)
	}
	two.shows(t, "one")
	two.is(t, settings.SavingStatus{State: settings.SavingStopped, Trouble: settings.TroubleGone, Unsaved: 1})
	if !two.Leave() {
		t.Error("Leave() = false when saved household vanished without known erase")
	}
	for name := range d.values {
		t.Errorf("%s is left", name)
	}
	ok(t, two.SaveAgain(t.Context()))
	two.is(t, settings.SavingStatus{Copied: true})
	d.holds(t, "one")
}

func TestReadingTheOtherWindowFails(t *testing.T) {
	d := newDisk()
	one, two := open(t, d), open(t, d)
	one.change(t, "one")
	one.clock.ring(t)
	d.unread = errDamaged
	if err := two.Elsewhere(t.Context()); !errors.Is(err, errDamaged) {
		t.Fatal(err)
	}
	// Nothing of this window is unsaved, so it says nothing, and looks again by itself.
	two.is(t, settings.SavingStatus{Copied: true})
	two.clock.ring(t)
	two.is(t, settings.SavingStatus{Copied: true})
	d.unread = nil
	two.clock.ring(t)
	two.shows(t, "one")
	if two.clock.planned != nil {
		t.Error("it looks again after it has seen everything")
	}
	for _, status := range two.told {
		if status.State != settings.SavingQuiet {
			t.Errorf("it told %+v", status)
		}
	}
}

func TestReadingTheOtherWindowFailsWithUnsavedChanges(t *testing.T) {
	d := newDisk()
	one, two := open(t, d), open(t, d)
	one.change(t, "one")
	one.clock.ring(t)
	two.change(t, "two")
	d.unread = errDamaged
	if err := two.Elsewhere(t.Context()); !errors.Is(err, errDamaged) {
		t.Fatal(err)
	}
	two.is(t, settings.SavingStatus{State: settings.SavingFails, Trouble: settings.TroubleUnread, Unsaved: 1})
	d.unread = nil
	two.clock.ring(t)
	two.is(t, settings.SavingStatus{State: settings.SavingStopped, Unsaved: 1})
	d.holds(t, "one") // the person decides what happens to "two"
}

func TestWhatCannotBeOpenedIsNotOverwritten(t *testing.T) {
	for name, test := range map[string]struct {
		spoil func(*disk)
		want  settings.Trouble
	}{
		"that this window cannot show": {func(*disk) {}, settings.TroubleUnusable},
		"damaged":                      {func(d *disk) { d.damaged[saved.DatasetKey], d.damaged[saved.BackupKey] = true, true }, settings.TroubleDamaged},
		"without knowing whose it is": {func(d *disk) {
			d.values[saved.OwnerKey], d.damaged[saved.OwnerKey] = "somebody", true
		}, settings.TroubleOwner},
		"without knowing which workspace it is": {func(d *disk) {
			d.values[saved.WorkspacesKey] = "{"
			delete(d.values, saved.BackupKey)
		}, settings.TroubleDamaged},
		"locked":                        {func(d *disk) { d.unread = keep.ErrLocked }, settings.TroubleLocked},
		"with an old passcode":          {func(d *disk) { d.values[saved.DatasetKey] = closedByPasscode }, settings.TroublePasscode},
		"a device that does not answer": {func(d *disk) { d.unread = context.DeadlineExceeded }, settings.TroubleUnread},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			things := fill(t, d)
			test.spoil(d)
			before := maps.Clone(d.values)

			w := closed(t, d)
			var home keep.Household = w.home
			if test.want == settings.TroubleUnusable {
				home = blind{w.home}
			}
			if _, err := w.Open(t.Context(), home); err == nil {
				t.Fatal("it opens")
			}
			w.is(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: test.want, Copied: true})
			w.change(t, "two")
			if w.clock.planned != nil {
				t.Error("a save is planned")
			}
			if err := w.Save(t.Context()); err == nil {
				t.Error("it saves")
			}
			ok(t, w.Elsewhere(t.Context()))
			if err := w.place.Set(map[string]string{"cashflux:prefs": "{}"}); !errors.Is(err, keep.ErrClosed) {
				t.Errorf("another value is written: %v", err)
			}
			if w.Leave() {
				t.Error("it asks whether to leave, although nothing can be saved")
			}
			if test.want != settings.TroubleDamaged && w.StartOver(t.Context()) == nil {
				t.Error("it starts over, although the household may be all right")
			}
			w.writesNothing(t, d, things)
			if !maps.Equal(before, d.values) {
				t.Error("something was written")
			}
		})
	}
}

func TestStartOverKeepsACopy(t *testing.T) {
	d := newDisk()
	first := open(t, d)
	first.change(t, "one")
	first.clock.ring(t)
	d.damaged[saved.DatasetKey], d.damaged[saved.BackupKey] = true, true
	original := d.values[saved.DatasetKey]

	w := closed(t, d)
	if err := w.open(t); !errors.Is(err, keep.ErrDamaged) {
		t.Fatal(err)
	}
	rescue, err := w.place.Rescue(t.Context())
	ok(t, err)
	if !strings.Contains(string(rescue), "locked:") {
		t.Error("the file does not have what cannot be read")
	}
	w.quietly(t, "new")
	d.fails = keep.ErrFull
	if err := w.StartOver(t.Context()); !errors.Is(err, keep.ErrFull) || w.Status().State != settings.SavingUnopened {
		t.Errorf("without room for the copy it starts over: %v", err)
	}
	d.fails = nil
	ok(t, w.StartOver(t.Context()))
	d.holds(t, "new")
	kept := false
	for name, value := range d.values {
		kept = kept || strings.HasPrefix(name, saved.RecoveryPrefix) && len(value) > len(original)
	}
	if !kept {
		t.Error("the damaged household is gone")
	}
	ok(t, w.StartOver(t.Context())) // once more changes nothing
	d.holds(t, "new")
}

func TestAnEarlierPasscode(t *testing.T) {
	d := newDisk()
	first := open(t, d)
	first.change(t, "one")
	first.clock.ring(t)
	plain := d.values[saved.DatasetKey]
	d.values[saved.DatasetKey] = closedByPasscode
	known := false
	place := keep.NewPlace(d, func(raw string) (string, error) {
		switch {
		case raw != closedByPasscode:
			return raw, nil
		case !known:
			return "", keep.ErrPasscode
		}
		return plain, nil
	})
	if _, err := place.Open(t.Context()); !errors.Is(err, keep.ErrPasscode) {
		t.Fatalf("Open = %v", err)
	}
	known = true
	seen, err := place.Open(t.Context())
	ok(t, err)
	if !strings.Contains(string(seen.Dataset), `"one"`) {
		t.Error("the household is not there")
	}
}

// The current app writes changes one after the other beside the checkpoint. A damaged one is left over from before, and
// the last save is there: nobody is asked about it.
func TestADamagedJournalIsRepaired(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	w.change(t, "one")
	w.clock.ring(t)
	stray := saved.WorkspacePrefix(saved.DefaultWorkspace) + "old:batch"
	d.values[stray], d.damaged[stray] = "x", true
	w = closed(t, d)
	ok(t, w.open(t))
	w.shows(t, "one")
	if _, there := d.values[stray]; there {
		t.Error("the damaged record is found again at every start")
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(d.values)), func(name string) bool { return strings.HasPrefix(name, saved.RecoveryPrefix) }) {
		t.Error("no copy was kept")
	}
	w.change(t, "two")
	w.clock.ring(t)
	d.holds(t, "one two")

	// While it is being repaired, another window writes, and that one cannot be read: now something is missing.
	d.values[stray], d.damaged[stray] = "x", true
	other := closed(t, d)
	d.during = func() { d.values[saved.GenerationKey] = "elsewhere" }
	other.decided(t, other.open(t))
	other.shows(t, "one two")
}

func TestAnotherWorkspace(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	w.change(t, "one")
	w.clock.ring(t)
	other := open(t, d)
	list, err := w.place.Get(saved.WorkspacesKey)
	ok(t, err)
	if list != "" {
		t.Fatal(list)
	}
	raw, err := store.Export(store.EmptyDataset())
	ok(t, err)
	ok(t, w.place.Set(map[string]string{saved.WorkspacesKey: `{"activeId":"work"}`, saved.DatasetKey: string(raw)}))
	ok(t, other.Elsewhere(t.Context()))
	other.shows(t, "")
	other.change(t, "two")
	other.clock.ring(t)
	d.holds(t, "two")

	// Two windows change the list of workspaces.
	if err := w.place.Set(map[string]string{saved.WorkspacesKey: `{"activeId":"work","workspaces":[]}`}); err != nil {
		t.Fatal(err)
	}
	_, err = other.place.Get(saved.WorkspacesKey)
	ok(t, err)
	ok(t, w.place.Set(map[string]string{saved.WorkspacesKey: `{"activeId":"work"}`}))
	if err := other.place.Set(map[string]string{saved.WorkspacesKey: `{}`}); !errors.Is(err, device.ErrElsewhere) {
		t.Errorf("the list of the other window is overwritten: %v", err)
	}
	if err := other.place.Set(map[string]string{saved.WorkspacesKey: `{`, saved.DatasetKey: "{}"}); err == nil {
		t.Error("a list that is none is written")
	}
}

func TestGet(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	w.change(t, "one")
	w.clock.ring(t)
	raw, err := w.place.Get(saved.DatasetKey)
	ok(t, err)
	if _, err := store.Import([]byte(raw)); err != nil {
		t.Errorf("the household is no plain export: %v", err)
	}
	d.values["cashflux:prefs"], d.damaged["cashflux:prefs"] = "x", true
	if _, err := w.place.Get("cashflux:prefs"); !errors.Is(err, errDamaged) {
		t.Errorf("a damaged value: %v", err)
	}
	d.unread = errDamaged
	if _, err := w.place.Get("cashflux:prefs"); !errors.Is(err, errDamaged) {
		t.Errorf("a device that does not answer: %v", err)
	}
	if _, err := w.place.Rescue(t.Context()); err == nil {
		t.Error("Rescue: no error")
	}
	if err := w.place.StartOver(t.Context(), []byte("{}")); err == nil {
		t.Error("StartOver: no error")
	}
	if _, _, err := closed(t, d).place.Look(t.Context()); !errors.Is(err, keep.ErrClosed) {
		t.Errorf("Look = %v", err)
	}
}

// A value is only written over when this window knows it.
func TestAValueThatWasNotReadStays(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	d.values["cashflux:prefs"] = "of another window"
	if err := w.place.Set(map[string]string{"cashflux:prefs": "x", "cashflux:more": "x"}); !errors.Is(err, device.ErrElsewhere) {
		t.Errorf("Set = %v", err)
	}
	if d.values["cashflux:prefs"] != "of another window" || d.values["cashflux:more"] != "" {
		t.Errorf("the device has %q", d.values)
	}
	_, err := w.place.Get("cashflux:prefs")
	ok(t, err)
	ok(t, w.place.Set(map[string]string{"cashflux:prefs": "x", "cashflux:more": "x"}))
	ok(t, w.place.Set(map[string]string{"cashflux:prefs": "y", "cashflux:more": ""}))
	if d.values["cashflux:prefs"] != "y" || d.values["cashflux:more"] != "" {
		t.Errorf("the device has %q", d.values)
	}
	d.values["cashflux:old"] = "x"
	ok(t, w.place.Set(map[string]string{"cashflux:old": ""}))
	if d.values["cashflux:old"] != "" {
		t.Error("what a person deletes is still there")
	}
}

// Another window has saved the household. A setting goes beside it, unless a newer CashFlux saved it.
func TestASettingBesideAnotherSave(t *testing.T) {
	d := newDisk()
	w, other := open(t, d), open(t, d)
	other.change(t, "one")
	other.clock.ring(t)
	ok(t, w.place.Set(map[string]string{"cashflux:prefs": "x"}))
	d.holds(t, "one")
	for name, spoil := range spoiled {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			w, other := open(t, d), open(t, d)
			other.change(t, "one")
			other.clock.ring(t)
			spoil(d)
			before := maps.Clone(d.values)
			if err := w.place.Set(map[string]string{"cashflux:prefs": "x"}); !errors.Is(err, device.ErrElsewhere) {
				t.Errorf("Set = %v", err)
			}
			if !maps.Equal(before, d.values) {
				t.Error("something was written")
			}
		})
	}
}

// While the household cannot be opened, this window can still have changes: the app makes some itself.
func TestOpeningGivesNoChangesUp(t *testing.T) {
	d := newDisk()
	other := open(t, d)
	other.change(t, "one")
	other.clock.ring(t)
	d.unread = errDamaged
	w := closed(t, d)
	if w.open(t) == nil {
		t.Fatal("it opens")
	}
	w.change(t, "two")
	d.unread = nil
	if err := w.Try(t.Context()); !errors.Is(err, keep.ErrUnsaved) {
		t.Errorf("Try = %v", err)
	}
	w.shows(t, "two")
	w.is(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleUnread, Unsaved: 1})
	_, through, err := w.Copy(t.Context())
	ok(t, err)
	w.Copied(through)
	ok(t, w.Try(t.Context()))
	w.shows(t, "one")
	w.is(t, settings.SavingStatus{Copied: true})
	d.holds(t, "one")
}

// The real clock, once.
func TestItSavesByItself(t *testing.T) {
	d := newDisk()
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	place := keep.NewPlace(d, nil)
	keeper := keep.New(place, keep.Options{})
	_, err = keeper.Open(t.Context(), device.New(app, device.Options{Drawer: place}))
	ok(t, err)
	w := &window{Keeper: keeper, app: app}
	w.change(t, "one")
	for range 200 {
		if keeper.Status().Unsaved == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	d.holds(t, "one")
}

func TestNamed(t *testing.T) {
	for text, want := range map[string]error{"IndexedDB transaction abort: QuotaExceededError": keep.ErrFull, "open IndexedDB transaction: SecurityError": keep.ErrRefused} {
		if err := keep.Named(errors.New(text)); !errors.Is(err, want) || !strings.Contains(err.Error(), text) {
			t.Errorf("%s: %v", text, err)
		}
	}
	if err := keep.Named(errDamaged); err != errDamaged || keep.Named(nil) != nil {
		t.Errorf("an error without a known name becomes %v", err)
	}
}

func TestTry(t *testing.T) {
	d := newDisk()
	w := closed(t, d)
	if err := w.Try(t.Context()); !errors.Is(err, keep.ErrClosed) {
		t.Errorf("before anything was opened: %v", err)
	}
	d.unread = errDamaged
	if w.open(t) == nil {
		t.Fatal("it opens")
	}
	if err := w.Try(t.Context()); !errors.Is(err, errDamaged) {
		t.Errorf("Try = %v", err)
	}
	if _, err := w.Rescue(t.Context()); !errors.Is(err, errDamaged) {
		t.Errorf("Rescue = %v", err)
	}
	d.unread = nil
	ok(t, w.Try(t.Context()))
	w.change(t, "one")
	d.fails = keep.ErrFull
	if err := w.Try(t.Context()); err == nil {
		t.Error("without room it saves")
	}
	d.fails = nil
	ok(t, w.Try(t.Context()))
	d.holds(t, "one")
	file, err := w.Rescue(t.Context())
	ok(t, err)
	if file.Name != "cashflux-damaged-"+w.clock.now.Format(time.DateOnly)+".json" || !strings.Contains(string(file.Data), "one") {
		t.Errorf("Rescue = %s with %d bytes", file.Name, len(file.Data))
	}
}

// The app offers something once the person's own change is saved, and not for what the app does itself.
func TestTheAppHearsThatAChangeIsSaved(t *testing.T) {
	w := open(t, newDisk())
	w.quietly(t, "by itself")
	ok(t, w.Save(t.Context()))
	if w.heard != 0 {
		t.Fatal("it hears of a save without a change of the person")
	}
	w.change(t, "one")
	w.clock.ring(t)
	ok(t, w.Save(t.Context()))
	if w.heard != 1 {
		t.Errorf("it heard %d times", w.heard)
	}
}

// The app looks and saves on behalf of a page. When the person leaves that page meanwhile, nothing is wrong
// with the storage: nobody hears of trouble, and what was begun is done.
func TestLeavingThePageIsNoTrouble(t *testing.T) {
	for name, act := range map[string]func(*window, context.Context) error{
		"look": func(w *window, ctx context.Context) error { return w.Elsewhere(ctx) },
		"save": func(w *window, ctx context.Context) error { return w.Save(ctx) },
		"alone": func(w *window, ctx context.Context) error {
			return w.Alone(ctx, func() error { return nil })
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			w := open(t, d)
			w.change(t, "one")
			ctx, leave := context.WithCancel(t.Context())
			d.reading, d.during = leave, leave
			ok(t, act(w, ctx))
			if got := w.Status(); got.State != settings.SavingQuiet || got.Trouble != "" {
				t.Errorf("the person hears %+v", got)
			}
			ok(t, w.Save(t.Context()))
			d.holds(t, "one")
		})
	}
}
