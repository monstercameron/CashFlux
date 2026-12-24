// SPDX-License-Identifier: MIT

package keep_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

const earlier = store.SchemaVersion - 1

// age gives a household the number of the version before. This one reads both.
func age(raw string) string {
	for _, version := range []int{store.SchemaVersion, store.SchemaVersion + 1} {
		for _, name := range []string{`"schemaVersion":`, `"schemaVersion": `} { // an export is indented, a checkpoint is not
			raw = strings.ReplaceAll(raw, name+strconv.Itoa(version), name+strconv.Itoa(version-1))
		}
	}
	return raw
}

// aged is a device on which the version before has saved the event "one", the event
// "journal" beside the checkpoint, and a second workspace that is not open.
func aged(t *testing.T) *disk {
	t.Helper()
	d := newDisk()
	w := open(t, d)
	w.change(t, "one")
	ok(t, w.Save(t.Context()))
	ok(t, w.home.AddBook(t.Context(), "boat", "Boat"))
	w.change(t, "sail")
	ok(t, w.home.OpenBook(t.Context(), saved.DefaultWorkspace))
	parked := map[string]string{}
	ok(t, json.Unmarshal([]byte(d.values[saved.ParkedPrefix+"boat"]), &parked))
	parked[saved.DatasetKey] = age(parked[saved.DatasetKey])
	raw, err := json.Marshal(parked)
	ok(t, err)
	d.values[saved.ParkedPrefix+"boat"] = string(raw)
	d.values[saved.DatasetKey] = age(d.values[saved.DatasetKey])
	d.values[saved.BackupKey] = saved.Backup{Workspace: saved.DefaultWorkspace, Checkpoint: d.values[saved.DatasetKey]}.Encode()
	base, err := saved.BaseOf(saved.DefaultWorkspace, d.values, func(name string) (string, bool, error) { v, ok := d.values[name]; return v, ok, nil })
	ok(t, err)
	app := closed(t, newDisk())
	from, err := app.app.Store().ChangeCursor()
	ok(t, err)
	app.quietly(t, "journal")
	through, err := app.app.Store().ChangeCursor()
	ok(t, err)
	page, err := app.app.Store().CaptureChanges(from, through, 64)
	ok(t, err)
	changes, err := base.Changes(page.Changes, "journal", func() {})
	ok(t, err)
	maps.Copy(d.values, changes.Values)
	if _, ok := d.before(t, saved.DefaultWorkspace); ok {
		t.Fatal("there is a copy already")
	}
	return d
}

func (d *disk) before(t *testing.T, workspace string) (saved.Before, bool) {
	t.Helper()
	raw, there := d.values[saved.BeforeName(earlier, workspace)]
	var out saved.Before
	if there {
		ok(t, json.Unmarshal([]byte(raw), &out))
	}
	return out, there
}

// restored is the device as it is after going back to the version before with the copy.
func (d *disk) restored(t *testing.T, workspace string) *disk {
	t.Helper()
	b, there := d.before(t, workspace)
	if !there {
		t.Fatalf("no copy of %s", workspace)
	}
	back := newDisk()
	back.values[saved.WorkspacesKey] = d.values[saved.WorkspacesKey]
	maps.Copy(back.values, b.Values)
	return back
}

func TestTheFirstSaveKeepsTheEarlierForm(t *testing.T) {
	d := aged(t)
	was := maps.Clone(d.values)
	w := open(t, d)
	w.shows(t, "journal one")
	if !maps.Equal(was, d.values) {
		t.Fatal("opening writes something")
	}
	w.change(t, "two")
	ok(t, w.Save(t.Context()))
	if got := saved.Version(d.values[saved.DatasetKey]); got != store.SchemaVersion {
		t.Fatalf("it is saved in version %d", got)
	}
	b, there := d.before(t, saved.DefaultWorkspace)
	if !there || b.Version != earlier || b.Workspace != saved.DefaultWorkspace || !b.At.Equal(w.clock.now) {
		t.Fatalf("the copy: %v, version %d of %s at %v", there, b.Version, b.Workspace, b.At)
	}
	for name, value := range b.Values {
		if was[name] != value {
			t.Errorf("%s is another one", name)
		}
	}
	for _, name := range []string{saved.DatasetKey, saved.GenerationKey, saved.HeadKey} {
		if b.Values[name] == "" {
			t.Errorf("%s is missing", name)
		}
	}
	d.restored(t, saved.DefaultWorkspace).holds(t, "journal one")

	kept := d.values[saved.BeforeName(earlier, saved.DefaultWorkspace)]
	w.change(t, "three")
	ok(t, w.Save(t.Context()))
	again := open(t, d)
	again.change(t, "four")
	ok(t, again.Save(t.Context()))
	if d.values[saved.BeforeName(earlier, saved.DefaultWorkspace)] != kept {
		t.Error("a later save touches the copy")
	}
	if has(w.rescues(t), saved.BeforeName(earlier, saved.DefaultWorkspace)) != kept {
		t.Error("the copy is not in the file for rescuing")
	}
}

func TestWithoutRoomForTheCopyNothingIsSaved(t *testing.T) {
	d := aged(t)
	was := maps.Clone(d.values)
	w := open(t, d)
	w.change(t, "two")
	d.fails = keep.ErrFull
	if w.Save(t.Context()) == nil {
		t.Fatal("it says that it is saved")
	}
	w.is(t, settings.SavingStatus{State: settings.SavingFails, Trouble: settings.TroubleNoRoom, Unsaved: 1})
	if !maps.Equal(was, d.values) {
		t.Error("something was written")
	}
	d.fails = nil
	w.clock.ring(t)
	w.is(t, settings.SavingStatus{})
	d.restored(t, saved.DefaultWorkspace).holds(t, "journal one")
	d.holds(t, "journal one two")
}

func TestTheCopyIsNotOfSomethingElse(t *testing.T) {
	d := aged(t)
	w := open(t, d)
	w.change(t, "two")
	d.unread = errDamaged
	if err := w.Save(t.Context()); err == nil {
		t.Fatal("it is saved without a copy")
	}
	d.unread = nil
	for name := range d.values {
		if strings.HasPrefix(name, saved.WorkspacePrefix(saved.DefaultWorkspace)) {
			d.damaged[name] = true
		}
	}
	if err := w.Save(t.Context()); !errors.Is(err, errDamaged) {
		t.Fatalf("a part of it cannot be read: %v", err)
	}
	clear(d.damaged)
	d.values[saved.GenerationKey] = "somebody else"
	if err := w.Save(t.Context()); err == nil {
		t.Fatal("it writes over what another window saved")
	}
	if _, there := d.before(t, saved.DefaultWorkspace); there {
		t.Error("there is a copy although nothing was saved")
	}
}

func TestOtherWorkspacesAreKeptAsWell(t *testing.T) {
	d := aged(t)
	was := d.values[saved.ParkedPrefix+"boat"]
	w := open(t, d)
	ok(t, w.home.OpenBook(t.Context(), "boat"))
	w.shows(t, "sail")
	b, there := d.before(t, "boat")
	if !there || b.Values[saved.ParkedPrefix+"boat"] != was {
		t.Errorf("the copy of the workspace that was opened: %v", there)
	}
	if b, _ := d.before(t, saved.DefaultWorkspace); b.Values[saved.HeadKey] == "" {
		t.Error("the one that was open lost its changes")
	}

	ok(t, w.home.OpenBook(t.Context(), saved.DefaultWorkspace))
	if b, _ = d.before(t, "boat"); b.Values[saved.ParkedPrefix+"boat"] != was {
		t.Error("the copy was replaced")
	}
	_, err := w.home.RemoveBook(t.Context(), "boat")
	ok(t, err)
	if _, there := d.before(t, "boat"); there {
		t.Error("a person deleted the workspace, and a copy of it is left")
	}
	if _, there := d.before(t, saved.DefaultWorkspace); !there {
		t.Error("the copy of the other one is gone")
	}
}

func TestDeletingAWorkspaceThatWasNeverOpened(t *testing.T) {
	d := aged(t)
	w := open(t, d)
	_, err := w.home.RemoveBook(t.Context(), "boat")
	ok(t, err)
	if _, there := d.before(t, "boat"); there {
		t.Error("a copy is left")
	}
}

func TestDeletingEverythingDeletesTheCopies(t *testing.T) {
	d := aged(t)
	w := open(t, d)
	ok(t, w.home.OpenBook(t.Context(), "boat"))
	d.damaged[saved.BeforeName(earlier, "boat")] = true
	_, err := w.home.Erase(t.Context(), "Boat")
	ok(t, err)
	for name := range d.values {
		if strings.HasPrefix(name, saved.BeforePrefix) {
			t.Errorf("%s is left", name)
		}
	}
}

func TestARepairKeepsTheEarlierForm(t *testing.T) {
	d := aged(t)
	d.damaged[saved.HeadKey] = true
	open(t, d).shows(t, "journal one")
	if got := saved.Version(d.values[saved.DatasetKey]); got != store.SchemaVersion {
		t.Fatalf("it is saved in version %d", got)
	}
	d.restored(t, saved.DefaultWorkspace).holds(t, "journal one")
}

func TestANewPasscodeKeepsTheEarlierForm(t *testing.T) {
	d, k := aged(t), &key{}
	w := withKey(t, d, k)
	ok(t, w.setCode(t, "new code"))
	d.lockIs(t, "new code")
	d.restored(t, saved.DefaultWorkspace).holds(t, "journal one")
}

// An early version closed the household with a passcode. The copy is of the opened one, because the
// passcode may be another one by the time somebody goes back.
func TestTheCopyNeedsNoPasscode(t *testing.T) {
	forgotten := false
	open := func(t *testing.T, w *window, forgets bool) {
		ok(t, w.Alone(t.Context(), func() error {
			return w.place.ChangeLock(t.Context(), func(now map[string]string, dataset, generation string) (*saved.LockChange, error) {
				forgotten = forgets
				return saved.NewLockChange("", applock.Config{}, now, dataset, generation, saved.Passcodes{}, true)
			})
		}))
	}
	for name, act := range map[string]func(*testing.T, *window){
		"a save":                           func(t *testing.T, w *window) { w.change(t, "two"); ok(t, w.Save(t.Context())) },
		"no passcode any more":             func(t *testing.T, w *window) { open(t, w, false) },
		"the passcode is not known by now": func(t *testing.T, w *window) { open(t, w, true) },
	} {
		t.Run(name, func(t *testing.T) {
			forgotten = false
			d := aged(t)
			dataset, _, err := saved.Dataset([]byte(d.values[saved.DatasetKey]))
			ok(t, err)
			for _, name := range []string{saved.HeadKey, saved.BackupKey, saved.RecordPrefix} {
				maps.DeleteFunc(d.values, func(key, _ string) bool { return strings.HasPrefix(key, name) })
			}
			d.values[saved.DatasetKey] = closedByPasscode
			place := keep.NewPlace(d, func(raw string) (string, error) {
				switch {
				case raw != closedByPasscode:
					return raw, nil
				case forgotten:
					return "", keep.ErrPasscode
				}
				return string(dataset), nil
			}).WithKey(&key{})
			w := closedOn(t, place)
			ok(t, w.open(t))
			act(t, w)
			if name != "a save" { // the household is still in the earlier form, and the first save copies it
				if _, there := d.before(t, saved.DefaultWorkspace); there || saved.Version(d.values[saved.DatasetKey]) != earlier {
					t.Errorf("a copy: %v, and the household is in version %d", there, saved.Version(d.values[saved.DatasetKey]))
				}
				w.change(t, "two")
				ok(t, w.Save(t.Context()))
			}
			b, _ := d.before(t, saved.DefaultWorkspace)
			if kept, _, err := saved.Dataset([]byte(b.Values[saved.DatasetKey])); err != nil || string(kept) != string(dataset) {
				t.Errorf("the copy is %.40q, %v", kept, err)
			}
			d.restored(t, saved.DefaultWorkspace).holds(t, "one")
		})
	}
}

// Somebody goes back to the version before while this window is open. It must not bring the new form back.
func TestAWindowDoesNotGoBackToTheEarlierForm(t *testing.T) {
	for name, changed := range map[string]bool{"without changes": false, "with a change": true} {
		t.Run(name, func(t *testing.T) {
			d := aged(t)
			was := maps.Clone(d.values)
			w := open(t, d)
			w.change(t, "two")
			ok(t, w.Save(t.Context()))
			_, err := w.home.Books(t.Context())
			ok(t, err)
			d.values = maps.Clone(was)
			act, want := w.Elsewhere, settings.SavingStatus{State: settings.SavingStopped, Trouble: settings.TroubleEarlier}
			if changed {
				w.change(t, "three")
				act, want.Unsaved = w.Save, 1
			}
			if err := act(t.Context()); !errors.Is(err, keep.ErrEarlier) {
				t.Fatalf("it goes on: %v", err)
			}
			w.is(t, want)
			w.shows(t, map[bool]string{false: "journal one two", true: "journal one three two"}[changed])
			for what, do := range map[string]func(context.Context) error{
				"opening what is saved": func(ctx context.Context) error { return w.OpenSaved(ctx, true) },
				"a new name":            func(ctx context.Context) error { return w.home.RenameBook(ctx, "boat", "Ship") },
				"saving":                w.Save,
			} {
				if do(t.Context()) == nil {
					t.Errorf("%s goes on", what)
				}
			}
			if !maps.Equal(was, d.values) {
				t.Error("something was written")
			}
			ok(t, open(t, d).Save(t.Context())) // a window that opens now may upgrade it again
		})
	}
}

// A setting is written without the household, and meets the earlier form there first.
func TestASettingDoesNotGoBesideTheEarlierForm(t *testing.T) {
	d := aged(t)
	was := maps.Clone(d.values)
	w := open(t, d)
	w.change(t, "two")
	ok(t, w.Save(t.Context()))
	d.values = maps.Clone(was)
	if err := w.home.RenameBook(t.Context(), "boat", "Ship"); err == nil {
		t.Error("the name was changed")
	}
	if !maps.Equal(was, d.values) {
		t.Error("something was written")
	}
}
