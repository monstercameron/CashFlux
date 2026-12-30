// SPDX-License-Identifier: MIT

package device_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// shelf is a store for files in which something can happen while a file is moved.
type shelf struct {
	*kerneltest.Files
	putting, reading func() // each runs once
	swaps            []byte // what comes out in place of the next contents
}

func once(do *func()) {
	if now := *do; now != nil {
		*do = nil
		now()
	}
}

func (s *shelf) Put(ctx context.Context, contents kernel.FileContents) error {
	once(&s.putting)
	return s.Files.Put(ctx, contents)
}

func (s *shelf) Get(ctx context.Context, id string) (kernel.FileContents, error) {
	out, err := s.Files.Get(ctx, id)
	if s.swaps != nil && err == nil {
		out.Data, s.swaps = s.swaps, nil
	}
	once(&s.reading)
	return out, err
}

// restored is a home with a store for files. Its household comes from a backup that has a photo and a
// table in it, so their contents are in the records.
type restored struct {
	*fixture
	files  *shelf
	host   *apphost.Host
	sent   []store.RecordChange // what sync is to send
	backup []byte
}

func restore(t *testing.T) *restored {
	t.Helper()
	from, _ := withFiles(t)
	file, err := from.Backup(t.Context(), "")
	ok(t, err)
	r := &restored{files: &shelf{Files: &kerneltest.Files{}}, backup: file.Data}
	r.fixture = &fixture{drawer: &drawer{values: map[string]string{}}, told: &counter{}, ai: &service{}}
	r.open(t)
	r.again(t)
	return r
}

// open is the app after it was started again.
func (r *restored) open(t *testing.T) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	r.app = app
	r.Device = device.New(app, device.Options{Drawer: r.drawer, Files: r.files, Observers: []kernel.Observer{r.told},
		KeepUnsent: func(_ string, changes []store.RecordChange, _ bool, _ map[string]string) (func(), error) {
			r.sent = append(r.sent, changes...)
			return func() {}, nil
		}})
	r.host, err = apphost.New(app, apphost.Options{Files: r.files, Settings: r.Device})
	ok(t, err)
	if raw := r.drawer.values["cashflux:dataset"]; raw != "" {
		ok(t, r.Enter(t.Context(), []byte(raw)))
	}
}

// again restores the backup.
func (r *restored) again(t *testing.T) {
	t.Helper()
	ok(t, failed(r.Accept(t.Context(), r.read(t, r.backup, "").ID)))
}

func (r *restored) moves(t *testing.T, want int) {
	t.Helper()
	if got := must(t, r.MoveFiles); got != want {
		t.Fatalf("it moves %d files, want %d", got, want)
	}
	ok(t, failed(r.Save(t.Context())))
}

// carried names the files whose contents are in their records.
func (r *restored) carried() string {
	var out []string
	for _, file := range r.app.Artifacts() {
		if artifacts.Carries(file) {
			out = append(out, file.ID)
		}
	}
	return strings.Join(out, " ")
}

// opens checks what somebody sees who opens a file.
func (r *restored) opens(t *testing.T, id, want string) {
	t.Helper()
	got, err := r.host.Artifacts.Contents(t.Context(), id)
	if err != nil || string(got.Data) != want {
		t.Errorf("%s opens as %q, %v, want %q", id, got.Data, err, want)
	}
}

const (
	photo = "picture"
	table = "day;\n\"1\""
)

func (r *restored) opensBoth(t *testing.T) {
	t.Helper()
	r.opens(t, "photo", photo)
	r.opens(t, "table", table)
}

// After a restore the contents are in the records. They go where files are kept, once, and nothing else
// changes: not what a person sees, not the history, not what sync sends and not what a backup holds.
func TestFilesMoveOutOfTheirRecords(t *testing.T) {
	r := restore(t)
	if got := r.carried(); got != "photo table" || len(r.files.IDs()) != 0 {
		t.Fatalf("after the restore %q are in the records and %v outside", got, r.files.IDs())
	}
	r.opensBoth(t)
	ok(t, failed(r.Save(t.Context())))
	before, err := r.app.Store().Snapshot()
	ok(t, err)
	told := len(r.told.receipts)
	r.sent = nil

	r.moves(t, 2)
	if got := r.carried(); got != "" || strings.Join(r.files.IDs(), " ") != "photo table" {
		t.Errorf("then %q are in the records and %v outside", got, r.files.IDs())
	}
	r.opensBoth(t)
	after, err := r.app.Store().Snapshot()
	ok(t, err)
	for i := range before.Artifacts {
		before.Artifacts[i].Bytes = nil
	}
	if !reflect.DeepEqual(before, after) {
		t.Error("something else changed in the household")
	}
	if len(r.sent) > 0 || len(r.told.receipts) != told {
		t.Errorf("it sends %d changes and tells of %d", len(r.sent), len(r.told.receipts)-told)
	}
	if raw := r.drawer.values["cashflux:dataset"]; strings.Contains(raw, `"bytes"`) || raw == "" {
		t.Error("the contents are still in what is saved of the household")
	}
	r.moves(t, 0)
	r.open(t)
	r.moves(t, 0)
	r.opensBoth(t)

	file, err := r.Backup(t.Context(), "")
	ok(t, err)
	r.backup = file.Data
	r.again(t)
	if r.carried() != "photo table" {
		t.Error("the next backup lacks a file")
	}
	r.moves(t, 2)
	r.opensBoth(t)
}

// What cannot be moved stays in its record, whole, and is moved when nothing is in the way any more.
func TestFilesStayInTheirRecords(t *testing.T) {
	for name, c := range map[string]struct {
		block, clear func(*testing.T, *restored)
		want         error
	}{
		"there is no room": {func(_ *testing.T, r *restored) { r.files.Allow(1) }, func(_ *testing.T, r *restored) { r.files.Allow(0) }, kernel.ErrNoRoom},
		"the store fails":  {func(_ *testing.T, r *restored) { r.files.Fail("Put", io.ErrUnexpectedEOF) }, func(_ *testing.T, r *restored) { r.files.Fail("Put", nil) }, io.ErrUnexpectedEOF},
		"it cannot be read back": {func(_ *testing.T, r *restored) { r.files.Fail("Get", io.ErrUnexpectedEOF) },
			func(_ *testing.T, r *restored) { r.files.Fail("Get", nil) }, io.ErrUnexpectedEOF},
		"others are under this ID": {func(_ *testing.T, r *restored) {
			r.files.KeepEarlier("photo", "image/png", []byte("another"))
			r.files.KeepEarlier("table", "text/csv", []byte("another"))
		}, func(_ *testing.T, r *restored) { r.files.Lose("photo"); r.files.Lose("table") }, kernel.ErrExists},
	} {
		t.Run(name, func(t *testing.T) {
			r := restore(t)
			c.block(t, r)
			if moved, err := r.MoveFiles(t.Context()); moved != 0 || !errors.Is(err, c.want) {
				t.Errorf("it moves %d, %v", moved, err)
			}
			if r.carried() != "photo table" {
				t.Errorf("only %q are in the records", r.carried())
			}
			r.opensBoth(t)
			c.clear(t, r)
			r.moves(t, 2)
			r.opensBoth(t)
		})
	}
	r := restore(t)
	r.files.swaps = []byte("written badly")
	if moved, err := r.MoveFiles(t.Context()); moved != 1 || !errors.Is(err, kernel.ErrDamaged) || r.carried() != "photo" {
		t.Errorf("one came back changed: %d, %v, %q", moved, err, r.carried())
	}
	r.files.Damage(t, "photo")
	r.moves(t, 1) // damaged contents are replaced
	r.opensBoth(t)
	r.Device = device.New(r.app, device.Options{Drawer: r.drawer})
	r.again(t)
	r.moves(t, 0) // there is nowhere to keep files
}

// Whatever a person does while a file is moved stays, and the file stays whole.
func TestSomethingHappensWhileAFileMoves(t *testing.T) {
	rename := func(t *testing.T, r *restored) {
		file, err := r.host.Artifacts.File(t.Context(), "photo")
		ok(t, err)
		ok(t, failed(r.host.Artifacts.Rename(t.Context(), "photo", "New roof", file.Stamp)))
	}
	pay := func(t *testing.T, r *restored) { ok(t, r.app.PutAccount(account("later"))) }
	// The file is removed for good, tidied up and restored. Its record looks as it did.
	round := func(t *testing.T, r *restored) {
		ok(t, failed(r.app.Store().DeleteArtifact("photo")))
		r.files.Lose("photo")
		r.again(t)
	}
	for name, c := range map[string]struct {
		do     func(*testing.T, *restored)
		moves  int
		called string
	}{
		"something else": {pay, 2, "Roof"}, "a new name": {rename, 1, "New roof"}, "removed and restored": {round, 2, "Roof"},
	} {
		for when, at := range map[string]func(*restored) *func(){
			"before it is kept": func(r *restored) *func() { return &r.files.putting },
			"after it was read": func(r *restored) *func() { return &r.files.reading },
		} {
			t.Run(name+" "+when, func(t *testing.T) {
				r := restore(t)
				*at(r) = func() { c.do(t, r) }
				r.moves(t, c.moves)
				for _, file := range r.app.Artifacts() {
					if file.ID == "photo" && file.Name != c.called {
						t.Errorf("the photo is called %q", file.Name)
					}
				}
				r.opensBoth(t)
			})
		}
	}
	r := restore(t)
	times := 0
	var always func()
	always = func() {
		times++
		ok(t, r.app.PutAccount(account(fmt.Sprint("busy", times))))
		r.files.putting = always
	}
	r.files.putting = always
	if moved, err := r.MoveFiles(t.Context()); moved != 0 || !errors.Is(err, store.ErrStaleCommit) {
		t.Errorf("while somebody writes all the time it moves %d, %v", moved, err)
	}
	r.files.putting = nil
	r.opensBoth(t)
	r.moves(t, 2)
}

// A new name that was given while the contents were in the record can still be undone. When it cannot any
// more, the contents move too.
func TestAnUndoableChangeKeepsTheContents(t *testing.T) {
	r := restore(t)
	file, err := r.host.Artifacts.File(t.Context(), "photo")
	ok(t, err)
	receipt, err := r.host.Artifacts.Rename(t.Context(), "photo", "New roof", file.Stamp)
	ok(t, err)
	r.moves(t, 1)
	ok(t, failed(r.host.Kernel.Undo(t.Context(), receipt)))
	r.opensBoth(t)
	entries, err := r.app.Store().ListAuditEntries(1000)
	ok(t, err)
	for _, entry := range entries {
		ok(t, r.app.Store().PutAuditEntry(entry.WithoutValues()))
	}
	r.moves(t, 1)
	r.opensBoth(t)
}

// Going back to a copy that has the contents in it gives exactly the household of that copy, and one to a
// copy without them finds them where files are kept.
func TestGoBackBringsTheSameFiles(t *testing.T) {
	r := restore(t)
	full, err := r.KeepCopy(t.Context(), settings.CopyDebts)
	ok(t, err)
	r.moves(t, 2)
	light, err := r.KeepCopy(t.Context(), settings.CopyLateDebts)
	ok(t, err)
	ok(t, failed(r.app.Store().DeleteArtifact("photo")))
	for _, back := range []struct{ id, carried string }{{full.ID, "photo table"}, {light.ID, ""}, {full.ID, "photo table"}} {
		before := r.drawer.values["cashflux:checkpoint-data:"+back.id]
		ok(t, failed(r.GoBack(t.Context(), back.id)))
		if r.carried() != back.carried {
			t.Errorf("%q are in the records, want %q", r.carried(), back.carried)
		}
		r.opensBoth(t)
		must(t, r.MoveFiles)
		ok(t, failed(r.Save(t.Context())))
		if r.carried() != "" {
			t.Errorf("%q stay in the records", r.carried())
		}
		r.opensBoth(t)
		if r.drawer.values["cashflux:checkpoint-data:"+back.id] != before {
			t.Error("the copy itself changed")
		}
	}
}

// A workspace that is closed keeps the contents in its records until it is opened.
func TestFilesOfAClosedWorkspaceMoveWhenItOpens(t *testing.T) {
	r := restore(t)
	first := must(t, r.Books).List[0].ID
	ok(t, r.AddBook(t.Context(), "second", "Second"))
	ok(t, r.OpenBook(t.Context(), "second"))
	r.moves(t, 0)
	ok(t, r.OpenBook(t.Context(), first))
	r.moves(t, 2)
	r.opensBoth(t)
}

// Moving is the app's own work: a window that has only done that takes over what another one saved.
func TestMovingGivesWayToAnotherWindow(t *testing.T) {
	r := restore(t)
	ok(t, failed(r.Save(t.Context())))
	other := home(t)
	ok(t, other.Enter(t.Context(), []byte(r.drawer.values["cashflux:dataset"])))
	ok(t, other.app.PutAccount(account("elsewhere")))
	if got := must(t, r.MoveFiles); got != 2 {
		t.Fatalf("it moves %d", got)
	}
	if again, err := r.Follow(t.Context(), other.saved(t)); err != nil || !again {
		t.Fatalf("Follow = %v, %v", again, err)
	}
	if !strings.Contains(r.accounts(), "elsewhere") {
		t.Error("the change of the other window is missing")
	}
	r.moves(t, 2)
	r.opensBoth(t)
}

// Only the household as a whole is written when contents move, so that the device does not hold them a
// third time. The next change is written by itself again.
func TestMovedFilesLeaveTheDisk(t *testing.T) {
	r := restore(t)
	to := &recorder{Drawer: r.drawer}
	r.Device = device.New(r.app, device.Options{Drawer: to, Files: r.files})
	ok(t, failed(r.Save(t.Context())))
	r.moves(t, 2)
	if len(to.added) != 0 || strings.Contains(r.drawer.values["cashflux:dataset"], `"bytes"`) {
		t.Errorf("%d changes are beside the household", len(to.added))
	}
	ok(t, r.app.PutAccount(account("later")))
	ok(t, failed(r.Save(t.Context())))
	if len(to.added) == 0 {
		t.Error("the next change writes the whole household")
	}
}

// The copy of a conflict keeps the contents that are only in the records here, although the household
// that sync hands over has none.
func TestACopyForSyncHasTheContents(t *testing.T) {
	r := restore(t)
	ours, err := r.ExportForSync("")
	ok(t, err)
	if bytes.Contains(ours, []byte(`"bytes"`)) {
		t.Error("sync gets the contents of files")
	}
	ok(t, r.KeepSyncConflictCopies(t.Context(), "conflict", ours, ours))
	list := must(t, r.Safety).Copies
	if len(list) == 0 {
		t.Fatal("there is no copy")
	}
	ok(t, failed(r.app.Store().DeleteArtifact("photo")))
	ok(t, failed(r.GoBack(t.Context(), list[0].ID)))
	r.opensBoth(t)
}

// Everything that can happen to a restored file, in any order, with the steps of
// formal/artifacts/MoveOut.tla. Every file that has a record opens as it was, at every point.
func TestAnyOrderOfMovingKeepsTheFiles(t *testing.T) {
	for round := range uint64(40) {
		t.Run(fmt.Sprint(round), func(t *testing.T) {
			dice := rand.New(rand.NewPCG(920, round))
			r := restore(t)
			nothing := func(kernel.Reader) (map[string]bool, error) { return nil, nil }
			for range 25 {
				step := func() {
					switch dice.IntN(7) {
					case 0:
						r.again(t)
					case 1:
						ok(t, failed(r.KeepCopy(t.Context(), settings.CopyDebts)))
						r.files.NameElsewhere("photo", true)
						r.files.NameElsewhere("table", true)
					case 2:
						if copies := must(t, r.Safety).Copies; len(copies) > 0 {
							ok(t, failed(r.GoBack(t.Context(), copies[dice.IntN(len(copies))].ID)))
						}
					case 3:
						ok(t, failed(r.app.Store().DeleteArtifact("photo")))
						ok(t, failed(r.Save(t.Context())))
					case 4:
						ok(t, failed(r.Save(t.Context())))
						_, err := r.host.Kernel.TidyFiles(t.Context(), nothing)
						ok(t, err)
					case 5: // another device has renamed the photo, and a record that is synced has no contents
						raw, err := r.ExportForSync("")
						ok(t, err)
						ds, err := store.Import(raw)
						ok(t, err)
						for _, file := range ds.Artifacts {
							if file.ID == "photo" {
								file.Name = fmt.Sprint("Roof ", dice.IntN(100))
								ok(t, r.app.SaveChangesOfOthers([]store.RecordChange{{Table: "artifacts", ID: file.ID, After: record(t, file)}}, ds.Settings.TwoDecimals))
							}
						}
					case 6:
						ok(t, r.app.PutAccount(account(fmt.Sprint("a", dice.IntN(100)))))
					}
				}
				switch dice.IntN(5) {
				case 0, 1:
					step()
				case 2:
					r.files.putting = step
				case 3:
					r.files.reading = step
				case 4:
					if dice.IntN(2) == 0 {
						ok(t, failed(r.Save(t.Context())))
					}
					r.open(t) // the app ended
				}
				if _, err := r.MoveFiles(t.Context()); err != nil && !errors.Is(err, store.ErrStaleCommit) {
					t.Fatal(err)
				}
				r.files.putting, r.files.reading = nil, nil
				for _, file := range r.app.Artifacts() {
					switch file.ID {
					case "photo":
						r.opens(t, file.ID, photo)
					case "table":
						r.opens(t, file.ID, table)
					}
				}
				if t.Failed() {
					return
				}
			}
			r.moves(t, len(strings.Fields(r.carried())))
		})
	}
}

func record(t *testing.T, file domain.Artifact) []byte {
	t.Helper()
	raw, err := json.Marshal(file)
	ok(t, err)
	return raw
}
