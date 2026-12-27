// SPDX-License-Identifier: MIT

package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// moveTries is how often MoveFiles begins again with a file because somebody has changed something
// meanwhile. After that it waits for the next time the app looks what is due.
const moveTries = 5

// MoveFiles moves contents that lie in the records of the open household to the store for files, and
// returns how many. They are in the records after a restore, because a backup carries them there: the
// restore writes the whole household in one step, and this comes afterwards. A household that was restored
// earlier, or was closed, gets the same when it is open.
//
// Each file goes by itself, in the order of formal/artifacts/MoveOut.tla: its contents are put into the
// store, read back and compared, and only then does the record let go of them, if nothing was written
// since. So the app can end at any point. The record names the file all the time, so tidying up leaves
// the contents alone. What cannot be moved stays in its record, where it can be opened just as well.
//
// The change is no command: it is in no history, is not synced and needs nobody's right. Whoever calls it
// saves the household afterwards.
func (d *Device) MoveFiles(ctx context.Context) (int, error) {
	if d.options.Files == nil {
		return 0, nil
	}
	records, _, err := d.app.Store().ListRecords(ctx, kernel.Artifacts.Table())
	if err != nil {
		return 0, fmt.Errorf("move files out of their records: %w", err)
	}
	moved, failures := 0, []error(nil)
	for _, record := range records {
		if _, ok := carried(record.Data); !ok {
			continue
		}
		done, err := d.moveFile(ctx, record.ID)
		if done {
			moved++
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("move file %q out of its record: %w", record.ID, err))
		}
	}
	return moved, errors.Join(failures...)
}

func (d *Device) moveFile(ctx context.Context, id string) (bool, error) {
	table, files := kernel.Artifacts.Table(), d.options.Files
	for range moveTries {
		record, at, err := d.app.Store().GetRecord(ctx, table, id)
		if err != nil {
			return false, err
		}
		file, ok := carried(record.Data)
		if !ok {
			return false, nil
		}
		if undoable, err := d.undoable(ctx, record); err != nil || undoable {
			return false, err
		}
		light, err := json.Marshal(artifacts.Light(file))
		if err != nil {
			return false, err
		}
		if err := files.Put(ctx, kernel.FileContents{ID: id, MIME: file.MIME, Data: file.Bytes}); err != nil {
			return false, err
		}
		kept, err := files.Get(ctx, id)
		if err != nil {
			return false, fmt.Errorf("read it back: %w", err)
		}
		if kept.MIME != file.MIME || !bytes.Equal(kept.Data, file.Bytes) {
			return false, fmt.Errorf("read it back: %w", kernel.ErrDamaged)
		}
		_, err = d.app.Store().CommitAt(ctx, at, []store.RecordChange{{Table: table, ID: id, Before: record.Data, After: light}})
		if !errors.Is(err, store.ErrStaleCommit) {
			return err == nil, err
		}
	}
	return false, store.ErrStaleCommit
}

// TendFiles does MoveFiles and then notes which files are on this device, so that it can tell later whether
// contents that are gone were lost here or are on another device. It reports whether the household has to
// be saved.
func (d *Device) TendFiles(ctx context.Context) (bool, error) {
	moved, err := d.MoveFiles(ctx)
	if moved > 0 {
		d.app.Log().InfoContext(ctx, "files were moved out of their records", "files", moved)
	}
	noted, noteErr := d.noteFiles(ctx)
	return moved > 0 || noted, errors.Join(err, noteErr)
}

// noteFiles notes the files whose contents are in the store. When something else is written meanwhile, it
// leaves that to the next time.
func (d *Device) noteFiles(ctx context.Context) (bool, error) {
	if d.options.Files == nil {
		return false, nil
	}
	table := kernel.Values.Table()
	record, at, err := d.app.Store().GetRecord(ctx, table, artifacts.PlacesKey)
	if err != nil {
		return false, err
	}
	var saved string
	if record.Data != nil && json.Unmarshal(record.Data, &saved) != nil {
		saved = ""
	}
	places, noted := artifacts.ReadPlaces(saved), false
	files := slices.DeleteFunc(d.app.Artifacts(), func(file domain.Artifact) bool { return places.Of(file.ID) == artifacts.WasHere })
	if len(files) == 0 {
		return false, nil
	}
	held, err := d.options.Files.Held(ctx)
	if err != nil {
		return false, fmt.Errorf("note which files are here: %w", err)
	}
	here := make(map[string]bool, len(held))
	for _, file := range held {
		here[file.ID] = true
	}
	for _, file := range files {
		if here[file.ID] {
			noted = places.Note(file.ID, artifacts.WasHere) || noted
		}
	}
	if !noted {
		return false, nil
	}
	after, err := json.Marshal(places.Text())
	if err != nil {
		return false, err
	}
	_, err = d.app.Store().CommitAt(ctx, at, []store.RecordChange{{Table: table, ID: artifacts.PlacesKey, Before: record.Data, After: after}})
	if errors.Is(err, store.ErrStaleCommit) {
		return false, nil
	}
	return err == nil, err
}

// tendedFiles reports whether a change is one of TendFiles, which does it again when it is given up.
func tendedFiles(c store.RecordChange) bool {
	return tookContentsOut(c) || c.Table == kernel.Values.Table() && c.ID == artifacts.PlacesKey
}

// carried returns the file of a saved record when the record holds its contents.
func carried(raw json.RawMessage) (domain.Artifact, bool) {
	var file domain.Artifact
	if !bytes.Contains(raw, []byte(`"bytes"`)) || json.Unmarshal(raw, &file) != nil {
		return file, false
	}
	return file, artifacts.Carries(file)
}

// undoable reports whether a change that can still be undone left the record of a file as it is now, such
// as a new name. An undo only goes on from exactly that, so the contents stay in the record until then.
func (d *Device) undoable(ctx context.Context, record store.RawRecord) (bool, error) {
	table := kernel.Artifacts.Table()
	now := kernel.Describe([]kernel.Change{{Table: table, ID: record.ID, After: record.Data}})
	entries, _, err := d.app.Store().ListRecords(ctx, kernel.History.Table())
	if err != nil {
		return false, err
	}
	for _, saved := range entries {
		var entry auditlog.Entry
		if !bytes.Contains(saved.Data, []byte(record.ID)) || json.Unmarshal(saved.Data, &entry) != nil || entry.Dropped {
			continue
		}
		for _, change := range entry.Changes {
			if change.Table == table && change.ID == record.ID && len(now) == 1 && change.After == now[0].After {
				return true, nil
			}
		}
	}
	return false, nil
}

// tookContentsOut reports whether a change is one of MoveFiles.
func tookContentsOut(c store.RecordChange) bool {
	if c.Table != kernel.Artifacts.Table() || c.After == nil {
		return false
	}
	before, had := carried(c.Before)
	if !had {
		return false
	}
	light, err := json.Marshal(artifacts.Light(before))
	return err == nil && bytes.Equal(light, c.After)
}
