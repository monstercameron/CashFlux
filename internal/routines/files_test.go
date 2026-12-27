// SPDX-License-Identifier: MIT

package routines_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// sharedFiles wraps kerneltest.Files with device-backed NamedElsewhere (via artifactstore.NamedIn),
// optional window count checking, and Ready gating matching the saving branch (#755).
type sharedFiles struct {
	*kerneltest.Files
	disk *disk

	mu          sync.Mutex
	extraErrors map[string]error
	ready       func(context.Context) error
	checkAlone  func() error
	tidyCalls   int
	namedCalls  int
	dropCalls   int
	inPageRead  int
	droppedOnPg bool
	beforeDrop  func()
	afterDrop   func()
	ignoreDisk  bool
	customNamed func(ids []string) (map[string]bool, error)
}

func newSharedFiles(d *disk) *sharedFiles {
	return &sharedFiles{Files: &kerneltest.Files{}, disk: d}
}

func (f *sharedFiles) Held(ctx context.Context) ([]kernel.HeldFile, error) {
	f.mu.Lock()
	f.tidyCalls++
	f.mu.Unlock()
	return f.Files.Held(ctx)
}

func (f *sharedFiles) NamedElsewhere(ctx context.Context, ids []string) (map[string]bool, error) {
	f.mu.Lock()
	f.namedCalls++
	ignore, custom, errs := f.ignoreDisk, f.customNamed, maps.Clone(f.extraErrors)
	f.mu.Unlock()
	if custom != nil {
		return custom(ids)
	}
	if ignore {
		return f.Files.NamedElsewhere(ctx, ids)
	}
	return artifactstore.NamedIn(f.disk.values, errs, ids)
}

func (f *sharedFiles) Alone(ctx context.Context, work func() error) error {
	f.mu.Lock()
	check, ready := f.checkAlone, f.ready
	f.mu.Unlock()
	if ready != nil {
		if err := ready(ctx); err != nil {
			return err
		}
	}
	if check != nil {
		if err := check(); err != nil {
			return err
		}
	}
	return f.Files.Alone(ctx, work)
}

func (f *sharedFiles) Drop(ctx context.Context, files []kernel.HeldFile) error {
	f.mu.Lock()
	f.dropCalls++
	if f.inPageRead > 0 {
		f.droppedOnPg = true
	}
	before, after := f.beforeDrop, f.afterDrop
	f.mu.Unlock()
	if before != nil {
		before()
	}
	err := f.Files.Drop(ctx, files)
	if after != nil {
		after()
	}
	return err
}

func addTestFile(t *testing.T, w *window, id, data string) {
	t.Helper()
	_, err := w.host.Artifacts.Add(t.Context(), artifacts.Draft{
		FileID: id,
		Upload: artifacts.Upload{Name: id + ".txt", MIME: "text/plain", Data: []byte(data)},
	})
	ok(t, err)
}

func removeTestFile(t *testing.T, w *window, id string) kernel.Receipt {
	t.Helper()
	receipt, err := w.host.Artifacts.Remove(t.Context(), []string{id})
	ok(t, err)
	return receipt
}

func hasID(files *sharedFiles, id string) bool {
	return slices.Contains(files.IDs(), id)
}

// TestFilesTidiedAfterDeletionAndUndoWindow verifies that routines deletes orphan contents stored by
// this version once nothing names them, never before the undo window expires, and never deletes files
// stored by earlier versions.
func TestFilesTidiedAfterDeletionAndUndoWindow(t *testing.T) {
	c := newComputer()
	files := newSharedFiles(c.disk)
	files.ignoreDisk = true // isolate kernel undo-window behavior from disk history text retention
	c.files = files

	w := c.window(t)
	w.household(t)

	// Orphan content from a failed DoWithFiles: never named by any record or undo.
	ok(t, files.Put(t.Context(), kernel.FileContents{ID: "orphan-ours", MIME: "text/plain", Data: []byte("orphan")}))
	// Content from an earlier version: must stay even when nothing names it.
	files.KeepEarlier("legacy-old", "text/plain", []byte("from v1"))
	// A kept file and a deleted file.
	addTestFile(t, w, "kept-doc", "important lease")
	addTestFile(t, w, "deleted-doc", "old receipt")
	receipt := removeTestFile(t, w, "deleted-doc")
	ok(t, w.keeper.Save(t.Context()))

	// Wait a day: routines runs its daily tidy.
	c.sleep(day)
	if hasID(files, "orphan-ours") {
		t.Fatalf("orphan content was not tidied by routines; left=%v", files.IDs())
	}
	if !hasID(files, "legacy-old") {
		t.Fatal("file stored by an earlier version was deleted automatically")
	}
	if !hasID(files, "kept-doc") {
		t.Fatal("active file was deleted")
	}
	if !hasID(files, "deleted-doc") {
		t.Fatal("deleted file within undo window was deleted")
	}

	// Still within 90 days (89 days after deletion): undo still works and contents remain.
	c.sleep(88 * day)
	if !hasID(files, "deleted-doc") {
		t.Fatal("deleted file disappeared before 90-day undo window ended")
	}
	// Undo brings deleted-doc back with its contents intact.
	_, err := w.host.Kernel.Undo(t.Context(), receipt)
	ok(t, err)
	got, err := w.host.Artifacts.Contents(t.Context(), "deleted-doc")
	if err != nil || string(got.Data) != "old receipt" {
		t.Fatalf("undone file contents = %q, %v; want %q", got.Data, err, "old receipt")
	}

	// Delete again, wait past the 90-day undo window: routines deletes the contents.
	removeTestFile(t, w, "deleted-doc")
	ok(t, w.keeper.Save(t.Context()))
	c.sleep(91 * day)
	if hasID(files, "deleted-doc") {
		t.Fatalf("deleted file past undo window was not tidied; left=%v", files.IDs())
	}
	if !hasID(files, "kept-doc") || !hasID(files, "legacy-old") {
		t.Fatalf("unexpected files remaining: %v", files.IDs())
	}

	// Legacy files are still shown in Stray and can be deleted only when the person asks.
	stray, err := w.host.Artifacts.Stray(t.Context())
	ok(t, err)
	if len(stray) != 1 || stray[0].ID != "legacy-old" {
		t.Fatalf("Stray = %+v, want [legacy-old]", stray)
	}
	ok(t, w.host.Artifacts.DropStray(t.Context(), stray))
	if hasID(files, "legacy-old") {
		t.Fatal("DropStray did not delete legacy file on request")
	}
}

// TestFilesNeverDeletedWhenUnsafe verifies that routines keeps every file when another window is
// open, when another workspace names it, when a backup/unreadable/encrypted record exists on disk,
// when an import under review references it, when the app is locked, or when saving failed.
func TestFilesNeverDeletedWhenUnsafe(t *testing.T) {
	t.Run("another window open retries once closed", func(t *testing.T) {
		c := newComputer()
		files := newSharedFiles(c.disk)
		c.files = files
		w := c.window(t)
		w.household(t)
		ok(t, files.Put(t.Context(), kernel.FileContents{ID: "stray-win", MIME: "text/plain", Data: []byte("x")}))
		files.OpenOther(true)
		c.sleep(day)
		if !hasID(files, "stray-win") {
			t.Fatal("file deleted while another window was open")
		}
		files.OpenOther(false)
		c.pass(2 * time.Minute)
		if hasID(files, "stray-win") {
			t.Fatalf("file was not tidied after the other window closed; left=%v", files.IDs())
		}
	})

	t.Run("app locked retries once unlocked", func(t *testing.T) {
		c := newComputer()
		files := newSharedFiles(c.disk)
		c.files = files
		w := c.window(t)
		w.household(t)
		ok(t, files.Put(t.Context(), kernel.FileContents{ID: "stray-lock", MIME: "text/plain", Data: []byte("x")}))
		w.locked = true
		c.sleep(day)
		if !hasID(files, "stray-lock") {
			t.Fatal("file deleted while app was locked")
		}
		w.locked = false
		c.pass(2 * time.Minute)
		if hasID(files, "stray-lock") {
			t.Fatalf("file was not tidied after unlock; left=%v", files.IDs())
		}
	})

	t.Run("other workspace, encrypted value, or unreadable record", func(t *testing.T) {
		for name, setup := range map[string]func(*computer, *sharedFiles){
			"other workspace": func(c *computer, _ *sharedFiles) {
				c.disk.values["cashflux:ws-data:other"] = `{"cashflux:dataset":"{\"artifacts\":[{\"id\":\"guarded-file\"}]}"}`
			},
			"backup copy": func(c *computer, _ *sharedFiles) {
				c.disk.values["cashflux:journal-recovery:1"] = `{"file":"guarded-file"}`
			},
			"encrypted value": func(c *computer, _ *sharedFiles) {
				c.disk.values["cashflux:ws-data:locked"] = `{"format":"cashflux-atrest-v1","data":"opaque"}`
			},
			"unreadable record": func(_ *computer, files *sharedFiles) {
				files.extraErrors = map[string]error{"cashflux:ws-data:broken": errors.New("corrupt")}
			},
		} {
			t.Run(name, func(t *testing.T) {
				c := newComputer()
				files := newSharedFiles(c.disk)
				c.files = files
				w := c.window(t)
				w.household(t)
				ok(t, files.Put(t.Context(), kernel.FileContents{ID: "guarded-file", MIME: "text/plain", Data: []byte("keep")}))
				setup(c, files)
				c.sleep(day)
				if !hasID(files, "guarded-file") {
					t.Fatalf("file deleted despite %s", name)
				}
			})
		}
	})

	t.Run("import under review keeps file", func(t *testing.T) {
		c := newComputer()
		files := newSharedFiles(c.disk)
		files.ignoreDisk = true
		c.files = files
		w := c.window(t)
		w.household(t)
		ok(t, files.Put(t.Context(), kernel.FileContents{ID: "review-file", MIME: "text/plain", Data: []byte("csv")}))
		ok(t, w.app.Store().SetKV("cashflux:import-draft:imp1", `{"head":{"id":"imp1","fileId":"review-file","begun":"2026-03-09T00:00:00Z"}}`))
		ok(t, w.keeper.Save(t.Context()))
		c.sleep(day)
		if !hasID(files, "review-file") {
			t.Fatal("file referenced by import under review was deleted")
		}
	})

	t.Run("save failure stops tidying", func(t *testing.T) {
		c := newComputer()
		files := newSharedFiles(c.disk)
		c.files = files
		w := c.window(t)
		w.household(t)
		ok(t, files.Put(t.Context(), kernel.FileContents{ID: "stray-unsaved", MIME: "text/plain", Data: []byte("x")}))
		c.disk.fails = errors.New("disk full")
		ok(t, w.app.PutTask(domain.Task{ID: "t1", Title: "unsaved", Status: domain.StatusOpen, Priority: domain.PriorityLow}))
		c.sleep(day)
		if !hasID(files, "stray-unsaved") {
			t.Fatal("file deleted while save was failing")
		}
		c.disk.fails = nil
		c.pass(2 * time.Minute)
		if hasID(files, "stray-unsaved") {
			t.Fatalf("file was not tidied once saving recovered; left=%v", files.IDs())
		}
	})

	t.Run("saving branch Ready gate blocks tidying until ready", func(t *testing.T) {
		c := newComputer()
		files := newSharedFiles(c.disk)
		readyErr := errors.New("version not started yet")
		files.ready = func(context.Context) error { return readyErr }
		c.files = files
		w := c.window(t)
		w.household(t)
		ok(t, files.Put(t.Context(), kernel.FileContents{ID: "stray-ready", MIME: "text/plain", Data: []byte("x")}))
		c.sleep(day)
		if !hasID(files, "stray-ready") {
			t.Fatal("file deleted before Ready allowed writes")
		}
	})
}

// TestFilesNotDeletedDuringOpeningOrBackup verifies that opening a household does not trigger TidyFiles
// immediately (only on the background daily check) and that a backup of the household keeps every
// referenced file intact.
func TestFilesNotDeletedDuringOpeningOrBackup(t *testing.T) {
	c := newComputer()
	files := newSharedFiles(c.disk)
	files.ignoreDisk = true
	c.files = files
	w := c.window(t)
	w.household(t)
	addTestFile(t, w, "backup-doc", "important contract")
	c.pass(time.Minute) // the device notes that it is here, which also looks at the store
	ok(t, files.Put(t.Context(), kernel.FileContents{ID: "stray-open", MIME: "text/plain", Data: []byte("orphan")}))
	ok(t, w.keeper.Save(t.Context()))

	// Reopen on the next day: right after opening/Look (within settle window), TidyFiles has NOT run yet.
	c.close()
	c.now = c.now.Add(day)
	w = c.window(t)
	beforeCalls := files.tidyCalls
	c.pass(5 * time.Second)
	if files.tidyCalls != beforeCalls {
		t.Fatalf("TidyFiles ran immediately on open (%d new calls)", files.tidyCalls-beforeCalls)
	}
	if !hasID(files, "stray-open") {
		t.Fatal("orphan deleted during open before background tidy")
	}

	// Backup reads every file record cleanly (here kernel.Files holds the bytes; verify both Backup
	// metadata and file contents remain intact).
	_, err := w.home.Backup(t.Context(), "")
	ok(t, err)
	got, err := w.host.Artifacts.Contents(t.Context(), "backup-doc")
	if err != nil || string(got.Data) != "important contract" {
		t.Fatalf("backed up file missing before tidy: %q, %v", got.Data, err)
	}

	// One minute later the background tidy runs and removes only the orphan.
	c.pass(2 * time.Minute)
	if hasID(files, "stray-open") {
		t.Fatal("orphan was not tidied on background check")
	}
	if !hasID(files, "backup-doc") {
		t.Fatal("backed up file was deleted")
	}
	got, err = w.host.Artifacts.Contents(t.Context(), "backup-doc")
	if err != nil || string(got.Data) != "important contract" {
		t.Fatalf("backed up file missing after tidy: %q, %v", got.Data, err)
	}
}

// TestFilesTidiedInRandomOrders exercises random sequences of adds, orphans, legacy files, imports
// under review, other workspaces, backups, deletions, undos, saves, window locks, and routine runs.
// No file needed by any record, undo, import, other workspace, backup, or earlier version may ever
// be deleted; and once nothing names a file stored by this version, routines removes it.
func TestFilesTidiedInRandomOrders(t *testing.T) {
	for round := range uint64(25) {
		rng := rand.New(rand.NewPCG(601, round))
		c := newComputer()
		files := newSharedFiles(c.disk)
		files.ignoreDisk = true // test kernel + fileuse + explicit elsewhere/legacy/review invariants
		c.files = files
		w := c.window(t)
		w.household(t)

		type fileState struct {
			data      string
			ours      bool
			record    bool
			deletedAt time.Time
			receipt   kernel.Receipt
			inReview  bool
			elsewhere bool
			orphan    bool
		}
		all := map[string]*fileState{}
		seq := 0
		nextID := func(prefix string) string {
			seq++
			return fmt.Sprintf("%s-%d", prefix, seq)
		}
		pick := func() string {
			if len(all) == 0 {
				return ""
			}
			keys := slices.Sorted(maps.Keys(all))
			return keys[rng.IntN(len(keys))]
		}
		checkInvariants := func(step int) {
			t.Helper()
			for _, id := range slices.Sorted(maps.Keys(all)) {
				st := all[id]
				stillNeeded := !st.ours || st.record || st.inReview || st.elsewhere ||
					(!st.deletedAt.IsZero() && !st.deletedAt.Before(c.now.AddDate(0, 0, -90)))
				if stillNeeded {
					got, err := files.Get(t.Context(), id)
					if err != nil || string(got.Data) != st.data {
						t.Fatalf("round %d step %d: needed file %s (state=%+v) missing or altered: %v %q",
							round, step, id, *st, err, got.Data)
					}
				}
			}
		}

		// Seed one legacy file in every round.
		legID := nextID("legacy")
		files.KeepEarlier(legID, "text/plain", []byte("legacy-data"))
		all[legID] = &fileState{data: "legacy-data", ours: false}

		for step := range 50 {
			switch rng.IntN(10) {
			case 0, 1: // add a normal file with record
				id := nextID("doc")
				data := fmt.Sprintf("body-%d-%d", round, step)
				addTestFile(t, w, id, data)
				all[id] = &fileState{data: data, ours: true, record: true}
			case 2: // leave an orphan put (as if DoWithFiles failed before record write)
				id := nextID("orphan")
				data := fmt.Sprintf("orphan-%d-%d", round, step)
				ok(t, files.Put(t.Context(), kernel.FileContents{ID: id, MIME: "text/plain", Data: []byte(data)}))
				all[id] = &fileState{data: data, ours: true, orphan: true}
			case 3: // delete a file with a record
				if id := pick(); id != "" && all[id].record && !all[id].inReview {
					receipt := removeTestFile(t, w, id)
					all[id].record = false
					all[id].deletedAt = c.now
					all[id].receipt = receipt
				}
			case 4: // undo a deletion if still within undo window
				if id := pick(); id != "" && !all[id].deletedAt.IsZero() && !all[id].deletedAt.Before(c.now.AddDate(0, 0, -90)) {
					_, err := w.host.Kernel.Undo(t.Context(), all[id].receipt)
					if err == nil {
						all[id].record = true
						all[id].deletedAt = time.Time{}
						all[id].receipt = kernel.Receipt{}
					}
				}
			case 5: // toggle import under review on a file that still exists
				if id := pick(); id != "" && all[id].ours {
					draftKey := "cashflux:import-draft:" + id
					if !all[id].inReview && hasID(files, id) {
						ok(t, w.app.Store().SetKV(draftKey, fmt.Sprintf(`{"head":{"id":%q,"fileId":%q,"begun":%q}}`, id, id, c.now.Format(time.RFC3339))))
						all[id].inReview = true
					} else if all[id].inReview {
						ok(t, w.app.Store().DeleteKV(draftKey))
						all[id].inReview = false
					}
				}
			case 6: // toggle elsewhere reference (other workspace / backup copy)
				if id := pick(); id != "" {
					if !all[id].elsewhere && hasID(files, id) {
						files.NameElsewhere(id, true)
						all[id].elsewhere = true
					} else if all[id].elsewhere {
						files.NameElsewhere(id, false)
						all[id].elsewhere = false
					}
				}
			case 7: // toggle another window open or app locked
				files.OpenOther(rng.IntN(3) == 0)
				w.locked = rng.IntN(4) == 0
			case 8: // advance a day (or 45 days) and let routines run
				if rng.IntN(3) == 0 {
					c.sleep(45 * day)
				} else {
					c.sleep(day)
				}
			case 9: // save or simulate routine look
				_ = w.keeper.Save(t.Context())
				c.pass(2 * time.Minute)
			}
			checkInvariants(step)
		}

		// Final settle: single window, unlocked, saved, past undo window.
		files.OpenOther(false)
		w.locked = false
		for id, st := range all {
			if st.inReview {
				ok(t, w.app.Store().DeleteKV("cashflux:import-draft:"+id))
				st.inReview = false
			}
			if st.elsewhere {
				files.NameElsewhere(id, false)
				st.elsewhere = false
			}
		}
		ok(t, w.keeper.Save(t.Context()))
		c.sleep(95 * day)
		c.pass(2 * time.Minute)
		checkInvariants(50)

		for _, id := range slices.Sorted(maps.Keys(all)) {
			st := all[id]
			wantPresent := !st.ours || st.record
			if got := hasID(files, id); got != wantPresent {
				t.Errorf("round %d: at end file %s present=%v, want %v (state=%+v)", round, id, got, wantPresent, *st)
			}
		}
	}
}

// Soon after a file is added the device has noted that it is here. When the contents are gone after that, the
// file is missing, and not only on another device.
func TestAnAddedFileIsNoted(t *testing.T) {
	c := newComputer()
	files := newSharedFiles(c.disk)
	c.files = files
	w := c.window(t)
	w.household(t)
	c.pass(time.Minute)
	addTestFile(t, w, "lease", "important contract")
	c.pass(time.Minute)
	files.Lose("lease")
	got, err := w.host.Artifacts.File(t.Context(), "lease")
	ok(t, err)
	if got.State != artifacts.Missing {
		t.Errorf("the file is %s", got.State)
	}
}

// Files of an early version are stored anew after the household is open and what is due is done and saved,
// one at a time with a pause. While the app is locked this waits, and one that fails does not end it.
func TestOlderFilesFollowTheOpening(t *testing.T) {
	c := newComputer()
	left, last, w := 3, time.Time{}, (*window)(nil)
	c.older = func() (bool, error) {
		if w == nil || w.locked || w.keeper.Status().State != settings.SavingQuiet {
			t.Errorf("it begins at %s, while something else is under way", c.now)
		}
		if c.now.Sub(last) < time.Second {
			t.Errorf("there is no pause before %s", c.now)
		}
		last = c.now
		left--
		if left == 1 {
			return true, errors.New("no room")
		}
		return left > 0, nil
	}
	w = c.window(t)
	if left != 3 {
		t.Error("the opening waits for it")
	}
	w.locked = true
	c.pass(time.Minute)
	if left != 3 {
		t.Error("it goes on while the app is locked")
	}
	w.locked = false
	c.pass(2 * time.Minute)
	if left != 0 {
		t.Errorf("%d files are left", left)
	}
}

// The contents of a household that was restored are in its records. Soon after the restore, or after the
// app is opened with a household that was restored earlier, they are beside it and saved like that, and
// tidying up leaves them alone. While the app is locked, nothing moves.
func TestFilesOfARestoredHouseholdMove(t *testing.T) {
	c := newComputer()
	files := newSharedFiles(c.disk)
	c.files = files
	w := c.window(t)
	w.household(t)
	addTestFile(t, w, "lease", "important contract")
	ok(t, w.keeper.Save(t.Context()))
	backup, err := w.home.Backup(t.Context(), "")
	ok(t, err)
	inRecords := func() bool { return strings.Contains(fmt.Sprint(c.disk.values), `"bytes"`) }
	whole := func(when string) {
		t.Helper()
		got, err := w.host.Artifacts.Contents(t.Context(), "lease")
		if err != nil || string(got.Data) != "important contract" {
			t.Fatalf("%s the file opens as %q, %v", when, got.Data, err)
		}
	}
	restore := func() {
		t.Helper()
		files.Lose("lease") // as on a new device
		in, err := w.home.Read(t.Context(), "backup.json", backup.Data, "")
		ok(t, err)
		_, err = w.home.Accept(t.Context(), in.ID)
		ok(t, err)
		whole("right after the restore")
	}

	restore()
	c.pass(time.Minute)
	if !hasID(files, "lease") || len(w.app.Artifacts()[0].Bytes) > 0 {
		t.Error("a minute after the restore the contents are still in the record")
	}
	whole("a minute after the restore")

	w.locked = true
	restore()
	c.pass(time.Minute)
	if hasID(files, "lease") {
		t.Error("contents move while the app is locked")
	}
	w.locked = false
	ok(t, w.keeper.Save(t.Context()))
	if !inRecords() {
		t.Fatal("this household was not saved as a restore leaves it")
	}
	c.close()
	c.now = c.now.Add(day)
	w = c.window(t)
	whole("on opening")
	c.pass(5 * time.Minute)
	if !hasID(files, "lease") || len(w.app.Artifacts()[0].Bytes) > 0 {
		t.Error("the household that was restored earlier still has them in the record")
	}
	whole("after it was opened")
	c.close()
	c.now = c.now.Add(40 * day)
	w = c.window(t)
	c.pass(5 * time.Minute)
	whole("much later")
}
