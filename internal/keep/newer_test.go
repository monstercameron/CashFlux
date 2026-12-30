// SPDX-License-Identifier: MIT

package keep_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// blind is a household that cannot show what the device holds.
type blind struct{ *device.Device }

func (blind) Enter(context.Context, []byte) error { return errDamaged }

type service struct{}

func (service) Models(context.Context, device.Access) ([]string, error) {
	return []string{"small", "large"}, nil
}

func (service) Search(context.Context, device.Access, string) (string, error) { return "", nil }

func (service) TryJev(context.Context, string) error { return nil }

// things are what a device holds that commands are about.
type things struct{ copy, book, file string }

// fill saves the event "one", a second workspace and a copy, so that every command has something to do.
func fill(t *testing.T, d *disk) things {
	t.Helper()
	w, ctx := open(t, d), t.Context()
	ok(t, w.app.PutAccount(domain.Account{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(100000, "USD")}))
	w.change(t, "one")
	ok(t, w.Save(ctx))
	ok(t, w.home.AddBook(ctx, "boat", "Boat"))
	ok(t, w.home.OpenBook(ctx, saved.DefaultWorkspace))
	copied, err := w.home.StartSample(ctx)
	ok(t, err)
	_, err = w.home.GoBack(ctx, copied.ID)
	ok(t, err)
	copied, err = w.home.StartSample(ctx)
	ok(t, err)
	_, err = w.home.GoBack(ctx, copied.ID)
	ok(t, err)
	d.holds(t, "one")
	file, err := w.home.Backup(ctx, "")
	ok(t, err)
	return things{copy: copied.ID, book: "boat", file: string(file.Data)}
}

// commands are all methods of a device that write. The others are in reading.
var commands = map[string]func(context.Context, *device.Device, things) error{
	"SetOutside": func(ctx context.Context, d *device.Device, _ things) error {
		_, err := d.SetOutside(ctx, true)
		return err
	},
	"AskLasting":   func(ctx context.Context, d *device.Device, _ things) error { _, err := d.AskLasting(ctx); return err },
	"LastingLater": func(ctx context.Context, d *device.Device, _ things) error { return d.LastingLater(ctx) },
	"Handed": func(ctx context.Context, d *device.Device, _ things) error {
		file, err := d.Backup(ctx, "")
		return errors.Join(err, d.Handed(ctx, file.ID))
	},
	"HandedLocal": func(ctx context.Context, d *device.Device, _ things) error {
		file, err := d.Backup(ctx, "")
		return errors.Join(err, d.HandedLocal(ctx, file.ID))
	},
	"Accept": func(ctx context.Context, d *device.Device, on things) error {
		in, err := d.Read(ctx, "backup.json", []byte(on.file), "")
		_, wrong := d.Accept(ctx, in.ID)
		return errors.Join(err, wrong)
	},
	"GoBack": func(ctx context.Context, d *device.Device, on things) error {
		_, err := d.GoBack(ctx, on.copy)
		return err
	},
	"KeepCopy": func(ctx context.Context, d *device.Device, _ things) error {
		_, err := d.KeepCopy(ctx, settings.CopyDebts)
		return err
	},
	"RemoveCopy":  func(ctx context.Context, d *device.Device, on things) error { return d.RemoveCopy(ctx, on.copy) },
	"StartSample": func(ctx context.Context, d *device.Device, _ things) error { _, err := d.StartSample(ctx); return err },
	"SetAIMode":   func(ctx context.Context, d *device.Device, _ things) error { return d.SetAIMode(ctx, settings.AIKey) },
	"SetKey": func(ctx context.Context, d *device.Device, _ things) error {
		return d.SetKey(ctx, settings.KeyDraft{Key: "sk-right-key-1234", Remember: true})
	},
	"RememberKey": func(ctx context.Context, d *device.Device, _ things) error { return d.RememberKey(ctx, false) },
	"RemoveKey":   func(ctx context.Context, d *device.Device, _ things) error { return d.RemoveKey(ctx) },
	"SetModel":    func(ctx context.Context, d *device.Device, _ things) error { return d.SetModel(ctx, "large") },
	"SetRelay":    func(ctx context.Context, d *device.Device, _ things) error { return d.SetRelay(ctx, true) },
	"SetJev":      func(ctx context.Context, d *device.Device, _ things) error { return d.SetJev(ctx, true) },
	"SetJevKey": func(ctx context.Context, d *device.Device, _ things) error {
		return d.SetJevKey(ctx, "sk-right-key-1234")
	},
	"RemoveJevKey":    func(ctx context.Context, d *device.Device, _ things) error { return d.RemoveJevKey(ctx) },
	"RemoveOldWebKey": func(ctx context.Context, d *device.Device, _ things) error { return d.RemoveOldWebKey(ctx) },
	"OpenBook":        func(ctx context.Context, d *device.Device, on things) error { return d.OpenBook(ctx, on.book) },
	"AddBook":         func(ctx context.Context, d *device.Device, _ things) error { return d.AddBook(ctx, "car", "Car") },
	"RenameBook": func(ctx context.Context, d *device.Device, on things) error {
		return d.RenameBook(ctx, on.book, "Ship")
	},
	"RemoveBook": func(ctx context.Context, d *device.Device, on things) error {
		_, err := d.RemoveBook(ctx, on.book)
		return err
	},
	"StartWith": func(ctx context.Context, d *device.Device, on things) error { return d.StartWith(ctx, on.book) },
	"Erase": func(ctx context.Context, d *device.Device, _ things) error {
		books, err := d.Books(ctx)
		if err != nil {
			return err
		}
		_, err = d.Erase(ctx, books.List[0].Name)
		return err
	},
	"Save": func(ctx context.Context, d *device.Device, _ things) error { _, err := d.Save(ctx); return err },
	"ApplySync": func(ctx context.Context, d *device.Device, _ things) error {
		return d.ApplySync(ctx, saved.DefaultWorkspace, nil, func() error { return nil })
	},
	"ApplySyncAt": func(ctx context.Context, d *device.Device, _ things) error {
		return d.ApplySyncAt(ctx, saved.DefaultWorkspace, nil, func(base uint64) (uint64, error) { return base, nil })
	},
	"ApplySyncSnapshotAt": func(ctx context.Context, d *device.Device, _ things) error {
		raw, err := store.Export(store.EmptyDataset())
		if err != nil {
			return err
		}
		_, err = d.ApplySyncSnapshotAt(ctx, saved.DefaultWorkspace, nil, raw, nil, func(base uint64) (uint64, error) { return base, nil })
		return err
	},
	"KeepReplacedSyncCopy": func(ctx context.Context, d *device.Device, _ things) error {
		ds := store.EmptyDataset()
		ds.Tasks = []domain.Task{{ID: "own", Title: "Before replace"}}
		raw, err := store.Export(ds)
		if err != nil {
			return err
		}
		return d.KeepReplacedSyncCopy(ctx, raw, 1)
	},
	"KeepSyncCopies": func(ctx context.Context, d *device.Device, _ things) error {
		raw, err := store.Export(store.EmptyDataset())
		if err != nil {
			return err
		}
		return d.KeepSyncCopies(ctx, raw, raw)
	},
	"KeepSyncConflictCopies": func(ctx context.Context, d *device.Device, _ things) error {
		raw, err := store.Export(store.EmptyDataset())
		if err != nil {
			return err
		}
		return d.KeepSyncConflictCopies(ctx, "conflict", raw, raw)
	},
	"KeepSample": func(ctx context.Context, d *device.Device, _ things) error {
		sample := store.EmptyDataset() // with nothing in it there is nothing to keep
		sample.Tasks = []domain.Task{{ID: "own", Title: "Mow the lawn"}}
		raw, err := store.Export(sample)
		if err != nil {
			return err
		}
		return d.KeepSample(ctx, raw)
	},
	"KeepDailySyncCopy": func(ctx context.Context, d *device.Device, _ things) error {
		ds := store.EmptyDataset()
		ds.Tasks = []domain.Task{{ID: "own", Title: "Before sync"}}
		raw, err := store.Export(ds)
		if err != nil {
			return err
		}
		return d.KeepDailySyncCopy(ctx, raw)
	},
	"MarkSwitchedSeen": func(ctx context.Context, d *device.Device, _ things) error { return d.MarkSwitchedSeen(ctx) },
}

// MoveFiles and TendFiles are among them: they write files beside the household and records in memory, and
// the caller saves those with Save. The routines call it only after a Save that succeeded.
var reading = []string{"Access", "Ask", "Backup", "BookCount", "BookFile", "Books", "Checks", "CopyFile", "Enter", "Export", "ExportForSync", "Follow", "Guard", "Hand", "HasFiles", "LastingDue", "LookForUpdate", "MoveFiles", "Outside", "Read", "Safety", "Service", "SwitchedDue", "TendFiles", "Window"}

// writesNothing tries everything that writes on the device.
func (w *window) writesNothing(t *testing.T, d *disk, on things) {
	t.Helper()
	before := maps.Clone(d.values)
	for name, command := range commands {
		_ = command(t.Context(), w.home, on) // some have nothing to do in an empty window, and say no error
		if !maps.Equal(before, d.values) {
			t.Fatalf("%s writes", name)
		}
	}
}

// The list above is complete, and each of its commands does write when a household is open.
func TestCommands(t *testing.T) {
	kind := reflect.TypeFor[*device.Device]()
	inherited := map[string]bool{}
	for _, area := range []reflect.Type{reflect.TypeFor[settings.Sync](), reflect.TypeFor[settings.Lock]()} {
		for i := range area.NumMethod() {
			inherited[area.Method(i).Name] = true
		}
	}
	for i := range kind.NumMethod() {
		name := kind.Method(i).Name
		if commands[name] == nil && !slices.Contains(reading, name) && !inherited[name] {
			t.Errorf("does %s write? Add it to commands or to reading", name)
		}
	}
	for name, command := range commands {
		d := newDisk()
		on := fill(t, d)
		w := open(t, d)
		if name == "Save" {
			w.quietly(t, "two")
		}
		if name == "RemoveKey" || name == "RememberKey" || name == "SetModel" || name == "SetAIMode" {
			ok(t, commands["SetKey"](t.Context(), w.home, on))
		}
		if name == "SetModel" {
			ok(t, commands["SetAIMode"](t.Context(), w.home, on))
		}
		if name == "RemoveJevKey" || name == "SetJev" {
			ok(t, commands["SetJevKey"](t.Context(), w.home, on))
		}
		if name == "RemoveOldWebKey" {
			ok(t, w.app.SetKV("cashflux:websearch-key", "old"))
			d.values["cashflux:websearch-key"] = "old"
		}
		before := maps.Clone(d.values)
		if err := command(t.Context(), w.home, on); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if maps.Equal(before, d.values) && name != "SetJev" && name != "RemoveJevKey" { // what is known of Jev stays in the window
			t.Errorf("%s writes nothing, so the tests with it prove nothing", name)
		}
	}
}

const later = `{"schemaVersion":999,"accounts":"in another form"}`

// spoiled are the ways in which a newer version can have left its household.
var spoiled = map[string]func(*disk){
	"as an export":    func(d *disk) { d.values[saved.DatasetKey] = later },
	"as a checkpoint": func(d *disk) { d.values[saved.DatasetKey] = saved.Checkpoint([]byte(later), "g") },
	"with a new journal": func(d *disk) {
		d.values[saved.HeadKey] = `{"version":2,"tail":{"in":"another form"}}`
		d.values[saved.GenerationKey] = "g"
	},
	"in another checkpoint": func(d *disk) {
		d.values[saved.DatasetKey] = `{"schemaVersion":1000,"cashfluxRecordCheckpoint":2,"parts":[]}`
	},
	"encrypted in another way": func(d *disk) {
		d.values[saved.GenerationKey], d.damaged[saved.DatasetKey], d.why = "g", true, keep.ErrNewer
	},
	"with a damaged checkpoint": func(d *disk) {
		d.values[saved.DatasetKey] = "{"
		d.values[saved.BackupKey] = saved.Backup{Workspace: saved.DefaultWorkspace, Checkpoint: later}.Encode()
	},
}

// A newer version has saved the household. It is not damaged, and nothing here writes on it.
func TestAHouseholdOfANewerVersion(t *testing.T) {
	for name, spoil := range spoiled {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			on := fill(t, d)
			spoil(d)
			before := maps.Clone(d.values)
			w := closed(t, d)
			if err := w.open(t); !errors.Is(err, keep.ErrNewer) {
				t.Fatalf("Open = %v", err)
			}
			w.is(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleNewer, Copied: true})
			w.change(t, "two")
			if w.StartOver(t.Context()) == nil {
				t.Error("it starts over")
			}
			if err := w.place.StartOver(t.Context(), []byte("{}")); !errors.Is(err, keep.ErrNewer) {
				t.Errorf("the place starts over: %v", err)
			}
			w.writesNothing(t, d, on)
			if w.clock.planned != nil || w.Leave() || !maps.Equal(before, d.values) {
				t.Error("it wants to save, or something was written")
			}
			file, err := w.Rescue(t.Context())
			ok(t, err)
			if len(file.Data) < len(before[saved.DatasetKey]) {
				t.Errorf("the file has only %d bytes", len(file.Data))
			}
		})
	}
}

// The same happens while a window of this version is open.
func TestANewerVersionSavesWhileThisWindowIsOpen(t *testing.T) {
	for name, spoil := range spoiled {
		for _, changed := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				d := newDisk()
				on := fill(t, d)
				w := open(t, d)
				meet := w.Elsewhere
				want := settings.SavingStatus{State: settings.SavingStopped, Trouble: settings.TroubleNewer, Copied: true}
				if changed {
					w.change(t, "two")
					meet, want.Unsaved, want.Copied = w.Save, 1, false
				}
				d.values[saved.GenerationKey] = "newer" // whoever writes a household gives it another one
				spoil(d)
				before := maps.Clone(d.values)
				if err := meet(t.Context()); !errors.Is(err, keep.ErrNewer) {
					t.Fatalf("it goes on: %v", err)
				}
				w.is(t, want)
				if w.clock.planned != nil {
					t.Error("it tries again, which cannot help")
				}
				if err := w.OpenSaved(t.Context(), true); !errors.Is(err, keep.ErrNewer) {
					t.Errorf("OpenSaved = %v", err)
				}
				if w.Leave() != changed {
					t.Error("the window warns without a reason, or not at all")
				}
				_ = w.Save(t.Context()) // waits for the one that Leave started
				if file, _, err := w.Copy(t.Context()); err != nil || changed != strings.Contains(string(file.Data), `"two"`) {
					t.Errorf("the copy of the window: %v", err)
				}
				w.writesNothing(t, d, on)
				if !maps.Equal(before, d.values) {
					t.Error("something was written")
				}
			})
		}
	}
}

// A household that belongs to an account on a server is neither opened nor saved: what this app saves
// would not get there, and the server's older state would take its place.
func TestAHouseholdOnAServer(t *testing.T) {
	const account = `{"serverId":"home","userId":"somebody"}`
	d := newDisk()
	on := fill(t, d)
	early := open(t, d)
	early.change(t, "two")
	quiet := open(t, d)
	d.values[saved.OwnerKey] = account
	before := maps.Clone(d.values)

	w := closed(t, d)
	if err := w.open(t); !errors.Is(err, keep.ErrServer) {
		t.Fatalf("Open = %v", err)
	}
	w.is(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleServer, Copied: true})
	if err := w.place.StartOver(t.Context(), []byte("{}")); !errors.Is(err, keep.ErrServer) || w.StartOver(t.Context()) == nil {
		t.Errorf("it starts over: %v", err)
	}
	w.writesNothing(t, d, on)

	// Another window connects the household while these are open.
	if err := early.Save(t.Context()); !errors.Is(err, keep.ErrServer) {
		t.Errorf("Save = %v", err)
	}
	early.is(t, settings.SavingStatus{State: settings.SavingStopped, Trouble: settings.TroubleServer, Unsaved: 1})
	if err := quiet.Elsewhere(t.Context()); !errors.Is(err, keep.ErrServer) {
		t.Errorf("Elsewhere = %v", err)
	}
	quiet.is(t, settings.SavingStatus{State: settings.SavingStopped, Trouble: settings.TroubleServer, Copied: true})
	for _, each := range []*window{early, quiet} {
		if each.clock.planned != nil {
			t.Error("it tries again, which cannot help")
		}
		each.writesNothing(t, d, on)
	}
	if !maps.Equal(before, d.values) {
		t.Error("something was written")
	}

	// Without a household yet, for example before the server was reached, it is the same.
	clear(d.values)
	d.values[saved.OwnerKey] = account
	if err := closed(t, d).open(t); !errors.Is(err, keep.ErrServer) {
		t.Errorf("an empty device: %v", err)
	}
}

// Whatever the window shows is on the device when it starts over, also when nothing has changed in it.
func TestStartOverSavesWhatTheWindowShows(t *testing.T) {
	for _, shows := range []string{"", "new"} {
		d := newDisk()
		fill(t, d)
		d.damaged[saved.DatasetKey], d.damaged[saved.BackupKey] = true, true
		w := closed(t, d)
		if shows != "" {
			w.quietly(t, shows)
		}
		if err := w.open(t); !errors.Is(err, keep.ErrDamaged) {
			t.Fatal(err)
		}
		ok(t, w.StartOver(t.Context()))
		// The window closes at once.
		next := open(t, d)
		next.shows(t, shows)
		if _, err := appstate.ParseDataset([]byte(d.dataset(t))); err != nil {
			t.Errorf("what is on the device: %v", err)
		}
		w.quietly(t, "more")
		ok(t, w.Save(t.Context()))
		d.holds(t, strings.TrimSpace("more "+shows))
	}
}

// dataset is the export in the checkpoint on the device.
func (d *disk) dataset(t *testing.T) string {
	t.Helper()
	raw, _, err := saved.Dataset([]byte(d.values[saved.DatasetKey]))
	ok(t, err)
	return string(raw)
}

// Nothing was ever saved here, and the window shows an example.
func TestAnExampleOnAnEmptyDeviceIsSaved(t *testing.T) {
	d := newDisk()
	w := closed(t, d)
	ok(t, w.app.Store().Load(store.SampleDataset()))
	if found, err := w.Open(t.Context(), w.home); found || err != nil {
		t.Fatalf("Open = %v, %v", found, err)
	}
	w.clock.ring(t)
	next := open(t, d)
	if here, there := w.app.Transactions(), next.app.Transactions(); len(here) == 0 || len(here) != len(there) {
		t.Errorf("the window shows %d transactions, and the device has %d", len(here), len(there))
	}
}
