// SPDX-License-Identifier: MIT

package keep_test

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

const boat = saved.ParkedPrefix + "boat"

// lose are the two ways in which the record called name can be lost: its text means nothing, or it cannot
// be decrypted.
func lose(name string) map[string]func(*disk) {
	return map[string]func(*disk){
		"broken":     func(d *disk) { d.values[name] = "{" },
		"unreadable": func(d *disk) { d.damaged[name] = true },
	}
}

func (d *disk) list(t *testing.T) workspace.Registry {
	t.Helper()
	var list workspace.Registry
	ok(t, json.Unmarshal([]byte(d.values[saved.WorkspacesKey]), &list))
	return list
}

func (w *window) rescues(t *testing.T) saved.RecoveryCopy {
	t.Helper()
	file, err := w.Rescue(t.Context())
	ok(t, err)
	var out saved.RecoveryCopy
	ok(t, json.Unmarshal(file.Data, &out))
	return out
}

// has says where a copy holds a record: as it was, or as it lies on the device.
func has(c saved.RecoveryCopy, name string) string {
	return c.Records[name] + c.ProtectedRecords[name]
}

// The household itself is whole, and its backup says which workspace it is.
func TestAListOfWorkspacesIsWrittenAnew(t *testing.T) {
	for name, spoil := range lose(saved.WorkspacesKey) {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			fill(t, d)
			d.values[saved.ParkedPrefix+"car"], d.damaged[saved.ParkedPrefix+"car"] = "x", true
			parked := d.values[boat]
			spoil(d)
			lost := d.values[saved.WorkspacesKey]

			w := open(t, d)
			w.shows(t, "one")
			list := d.list(t)
			if list.ActiveID != saved.DefaultWorkspace || !list.Has("boat") || !list.Has("car") || len(list.Workspaces) != 3 {
				t.Errorf("the list is %+v", list)
			}
			if d.values[boat] != parked {
				t.Error("another workspace was changed")
			}
			kept := false
			for name, value := range d.values {
				var c saved.RecoveryCopy
				if strings.HasPrefix(name, saved.RecoveryPrefix) && json.Unmarshal([]byte(value), &c) == nil {
					kept = kept || strings.Contains(has(c, saved.WorkspacesKey), lost) && strings.Contains(c.Checkpoint, `"one"`)
				}
			}
			if !kept {
				t.Error("no copy of the damaged list was kept")
			}
			ok(t, w.home.OpenBook(t.Context(), "boat"))
			ok(t, w.home.OpenBook(t.Context(), saved.DefaultWorkspace))
			w.shows(t, "one")
		})
	}
}

// Nobody can say which workspace the household belongs to: the backup is from another time.
func TestStartOverWithoutAListOfWorkspaces(t *testing.T) {
	for name, spoil := range lose(saved.WorkspacesKey) {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			fill(t, d)
			w := open(t, d)
			ok(t, w.home.OpenBook(t.Context(), "boat")) // so that the first one is put away
			w.change(t, "two")
			ok(t, w.Save(t.Context()))
			stray := saved.WorkspacePrefix("boat") + "old:batch"
			d.values[stray] = "{}"
			d.values[saved.BackupKey] = saved.Backup{Workspace: "boat", Checkpoint: "older"}.Encode()
			spoil(d)
			before := maps.Clone(d.values)

			w = closed(t, d)
			if err := w.open(t); !errors.Is(err, keep.ErrDamaged) {
				t.Fatalf("Open = %v", err)
			}
			c := w.rescues(t)
			if !strings.Contains(c.Checkpoint+strings.Join(values(c.Records, saved.RecordPrefix), ""), "two") || c.Backup == "" || c.Records[stray] == "" || !strings.Contains(has(c, saved.WorkspacesKey), before[saved.WorkspacesKey]) ||
				!strings.Contains(c.Records[saved.ParkedPrefix+saved.DefaultWorkspace], "one") || c.ReadErrors["workspace"] == "" {
				t.Errorf("the file has not everything: %+v", c)
			}
			if !maps.Equal(before, d.values) {
				t.Fatal("something was written")
			}

			w.quietly(t, "new")
			d.during = func() { d.values[saved.WorkspacesKey] += " " }
			if err := w.StartOver(t.Context()); !errors.Is(err, keep.ErrChanged) {
				t.Errorf("another window writes meanwhile: %v", err)
			}
			ok(t, w.StartOver(t.Context()))
			w.is(t, settings.SavingStatus{Copied: true})
			d.holds(t, "new")
			list := d.list(t)
			if list.ActiveID == "boat" || list.ActiveID == saved.DefaultWorkspace || !list.Has(saved.DefaultWorkspace) || len(list.Workspaces) != 2 {
				t.Errorf("the list is %+v", list)
			}
			if _, there := d.values[stray]; there {
				t.Error("the old journal is still there")
			}
			if c := w.rescues(t); !strings.Contains(strings.Join(values(c.Records, saved.RecoveryPrefix), ""), "two") {
				t.Error("the household from before is gone")
			}
			ok(t, w.home.OpenBook(t.Context(), saved.DefaultWorkspace))
			w.shows(t, "one")
		})
	}
}

func values(records map[string]string, prefix string) []string {
	var out []string
	for name, value := range records {
		if strings.HasPrefix(name, prefix) {
			out = append(out, value)
		}
	}
	return out
}

// Nothing else is on the device, so the new household takes the usual workspace.
func TestStartOverInTheUsualWorkspace(t *testing.T) {
	d := newDisk()
	w := open(t, d)
	w.change(t, "one")
	w.clock.ring(t)
	d.values[saved.WorkspacesKey] = "{"
	delete(d.values, saved.BackupKey)
	w = closed(t, d)
	if w.open(t) == nil {
		t.Fatal("it opens")
	}
	w.quietly(t, "new")
	ok(t, w.StartOver(t.Context()))
	if list := d.list(t); list.ActiveID != saved.DefaultWorkspace || len(list.Workspaces) != 1 {
		t.Errorf("the list is %+v", list)
	}
	d.holds(t, "new")
}

// It may be a household on a server, so this app does not even offer to replace it.
func TestAnOwnerThatNobodyCanRead(t *testing.T) {
	for name, more := range map[string]func(*disk){
		"alone": func(*disk) {},
		"and no list of workspaces": func(d *disk) {
			d.values[saved.WorkspacesKey] = "{"
			delete(d.values, saved.BackupKey)
		},
		"and no household": func(d *disk) { d.damaged[saved.DatasetKey], d.damaged[saved.BackupKey] = true, true },
	} {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			fill(t, d)
			d.values[saved.OwnerKey], d.damaged[saved.OwnerKey] = "somebody", true
			more(d)
			before := maps.Clone(d.values)
			w := closed(t, d)
			if err := w.open(t); !errors.Is(err, keep.ErrOwner) {
				t.Fatalf("Open = %v", err)
			}
			w.is(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleOwner, Copied: true})
			if err := w.StartOver(t.Context()); err == nil {
				t.Error("it starts over")
			}
			if err := w.place.StartOver(t.Context(), []byte("{}")); !errors.Is(err, keep.ErrOwner) {
				t.Errorf("StartOver = %v", err)
			}
			c := w.rescues(t)
			if has(c, saved.OwnerKey) != "locked:somebody" || !strings.Contains(c.Checkpoint+c.ProtectedRecords[saved.DatasetKey], `one`) || c.Records[boat] == "" {
				t.Errorf("the file has not everything: %+v", c)
			}
			if !maps.Equal(before, d.values) {
				t.Error("something was written")
			}
		})
	}
	// Text that means nothing still says that somebody is there.
	d := newDisk()
	fill(t, d)
	d.values[saved.OwnerKey], d.values[saved.WorkspacesKey] = "{", "{"
	w := closed(t, d)
	if err := w.open(t); !errors.Is(err, keep.ErrServer) {
		t.Fatalf("Open = %v", err)
	}
	if err := w.place.StartOver(t.Context(), []byte("{}")); !errors.Is(err, keep.ErrServer) {
		t.Errorf("StartOver = %v", err)
	}
	if c := w.rescues(t); c.Owner != "{" {
		t.Errorf("the owner in the file is %q", c.Owner)
	}
}

// Losing the list does not hide that a newer version has saved.
func TestStartOverNeverReplacesANewerBackup(t *testing.T) {
	d := newDisk()
	fill(t, d)
	raw, err := json.Marshal(map[string]any{"schemaVersion": store.SchemaVersion + 5, "cashfluxRecordCheckpoint": 1, "dataset": map[string]any{}})
	ok(t, err)
	d.damaged[saved.DatasetKey] = true
	d.values[saved.BackupKey] = saved.Backup{Workspace: "boat", Checkpoint: string(raw)}.Encode()
	d.values[saved.WorkspacesKey] = "{"
	before := maps.Clone(d.values)
	if err := closed(t, d).place.StartOver(t.Context(), []byte("{}")); !errors.Is(err, keep.ErrNewer) {
		t.Errorf("StartOver = %v", err)
	}
	if !maps.Equal(before, d.values) {
		t.Error("something was written")
	}
}
