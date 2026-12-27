// SPDX-License-Identifier: MIT

package device

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/checkpoint"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

const sampleKey = "cashflux:sampleActive"

// entry is a copy in the list of the device. Earlier versions wrote a checkpoint only, which was always
// of the open workspace.
type entry struct {
	checkpoint.Checkpoint
	BookID string           `json:"workspace,omitempty"`
	Book   string           `json:"workspaceName,omitempty"`
	Color  string           `json:"workspaceColor,omitempty"`
	Why    settings.CopyWhy `json:"why,omitempty"`
	Count  int              `json:"count,omitempty"`
}

// copies returns those on the device, oldest first.
func (d *Device) copies() ([]entry, error) {
	var out []entry
	return out, d.load(copiesKey, &out)
}

// shown returns the copies for the page, newest first. Of those from the same moment, the one that was kept
// last is the newest.
func shown(all []entry, books workspace.Registry) []settings.Copy {
	var out []settings.Copy
	for _, each := range slices.Backward(all) {
		out = append(out, each.shown(books))
	}
	slices.SortStableFunc(out, func(a, b settings.Copy) int { return b.At.Compare(a.At) })
	return out
}

func (e entry) shown(books workspace.Registry) settings.Copy {
	name := e.Book
	if book, ok := books.Get(cmp.Or(e.BookID, books.ActiveID)); ok {
		name = book.Name
	}
	why := e.Why
	if repair := settings.CopyWhy(e.Repair); why == "" { // an earlier version made it
		if _, ok := originals[repair]; ok {
			why = repair
		}
	}
	return settings.Copy{ID: e.ID, Workspace: name, At: e.At, Why: cmp.Or(why, settings.CopyBulk), Count: e.Count}
}

// keeping collects the copies of one command.
type keeping struct {
	d    *Device
	why  settings.CopyWhy
	all  []entry
	raw  map[string]string
	main string // the copy of the open workspace
	// replaces says which earlier copies the new ones take the place of. Nil means none.
	replaces func(entry) (bool, error)
}

// add keeps a workspace. One with nothing in it is left out.
func (k *keeping) add(book workspace.Workspace, ds store.Dataset, open bool) error {
	if contentsOf(ds).bare {
		return nil
	}
	return k.addSide(book, ds, k.why, open)
}

func (k *keeping) addSide(book workspace.Workspace, ds store.Dataset, why settings.CopyWhy, open bool) error {
	// A household that sync hands over comes without the contents of files. Those that are only in the
	// records here have to be in the copy, because nothing else has them.
	appstate.KeepContents(&ds, k.d.app.Artifacts())
	raw, err := store.Export(ds)
	if err != nil {
		return fmt.Errorf("keep a copy: %w", err)
	}
	made := entry{
		Checkpoint: checkpoint.Checkpoint{ID: newID(), At: k.d.app.ClockNow(), Label: string(why), Size: len(raw)},
		BookID:     book.ID, Book: book.Name, Color: book.Color, Why: why,
	}
	if k.raw == nil {
		k.raw = make(map[string]string)
	}
	k.all, k.raw[made.ID] = append(k.all, made), string(raw)
	if open {
		k.main = made.ID
	}
	return nil
}

// KeepSample keeps the sample household before one from the server takes its place, so that nothing is
// lost that somebody entered into it.
func (d *Device) KeepSample(ctx context.Context, sampleJSON []byte) error {
	sample, err := store.Import(sampleJSON)
	if err != nil {
		return fmt.Errorf("read the sample: %w", err)
	}
	return d.do(ctx, "keepSample", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		open, _ := books.Active()
		values, keep := make(map[string]string), keeping{d: d, why: settings.CopyJoined}
		if err := keep.add(open, sample, true); err != nil {
			return err
		}
		if err := keep.into(values); err != nil {
			return err
		}
		return d.save(values)
	})
}

// KeepSyncCopies saves both sides of a sync conflict (this device's household and the server's copy)
// atomically so a person can inspect or restore either copy later from Settings -> Data.
// Repeated calls for the same server snapshot in the same household replace that conflict's copies
// in place without disturbing other households or distinct conflicts.
func (d *Device) KeepSyncCopies(ctx context.Context, localJSON, serverJSON []byte) error {
	sum := sha256.Sum256(serverJSON)
	return d.KeepSyncConflictCopies(ctx, hex.EncodeToString(sum[:12]), localJSON, serverJSON)
}

// KeepSyncConflictCopies saves both sides of a specific sync conflict (identified by conflictID)
// for the open household. Repeated tries of the same conflict replace only that conflict's earlier
// pair in the same household; safety copies of other households are never removed.
func (d *Device) KeepSyncConflictCopies(ctx context.Context, conflictID string, localJSON, serverJSON []byte) error {
	localDS, err := store.Import(localJSON)
	if err != nil {
		return fmt.Errorf("read local sync copy: %w", err)
	}
	serverDS, err := store.Import(serverJSON)
	if err != nil {
		return fmt.Errorf("read server sync copy: %w", err)
	}
	return d.do(ctx, "keepSyncCopies", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		open, _ := books.Active()
		values, keep := make(map[string]string), keeping{d: d, why: settings.CopyConflict}
		if err := keep.addSide(open, localDS, settings.CopyConflict, true); err != nil {
			return err
		}
		if err := keep.addSide(open, serverDS, settings.CopyServer, false); err != nil {
			return err
		}
		if conflictID != "" {
			keep.all[0].Slot = string(settings.CopyConflict) + ":" + conflictID
			keep.all[1].Slot = string(settings.CopyServer) + ":" + conflictID
		}
		if err := keep.into(values); err != nil {
			return err
		}
		return d.save(values)
	})
}

// KeepDailySyncCopy saves one safety copy per workspace per calendar day before the first
// combination of changes from another device. Empty households and repeated calls on the same
// day are no-ops.
func (d *Device) KeepDailySyncCopy(ctx context.Context, localJSON []byte) error {
	ds, err := store.Import(localJSON)
	if err != nil {
		return fmt.Errorf("read local household for daily sync copy: %w", err)
	}
	if contentsOf(ds).bare {
		return nil
	}
	return d.do(ctx, "keepDailySyncCopy", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		open, _ := books.Active()
		all, err := d.copies()
		if err != nil {
			return err
		}
		now := d.app.ClockNow()
		for _, old := range all {
			if cmp.Or(old.BookID, books.ActiveID) == open.ID && old.Why == settings.CopySync && checkpoint.SameDay(old.At, now) {
				return nil
			}
		}
		values, keep := make(map[string]string), keeping{d: d, why: settings.CopySync}
		if err := keep.addSide(open, ds, settings.CopySync, true); err != nil {
			return err
		}
		if err := keep.into(values); err != nil {
			return err
		}
		return d.save(values)
	})
}

// KeepReplacedSyncCopy saves a safety copy before an incoming whole copy removes or turns back
// entries that this device has, even when today's daily sync copy already exists.
// Empty households and zero counts are no-ops.
func (d *Device) KeepReplacedSyncCopy(ctx context.Context, localJSON []byte, count int) error {
	if count <= 0 {
		return nil
	}
	ds, err := store.Import(localJSON)
	if err != nil {
		return fmt.Errorf("read local household for replaced sync copy: %w", err)
	}
	if contentsOf(ds).bare {
		return nil
	}
	return d.do(ctx, "keepReplacedSyncCopy", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		open, _ := books.Active()
		values := make(map[string]string)
		if err := d.stageReplacedSyncCopy(open, ds, count, values); err != nil {
			return err
		}
		return d.save(values)
	})
}

func (d *Device) stageReplacedSyncCopy(open workspace.Workspace, ds store.Dataset, count int, values map[string]string) error {
	keep := keeping{d: d, why: settings.CopyReplaced}
	if err := keep.addSide(open, ds, settings.CopyReplaced, true); err != nil {
		return err
	}
	keep.all[len(keep.all)-1].Count = count
	return keep.into(values)
}

// into adds the copies to what a command saves. The cap and in-place slot replacement apply per
// household so saving a copy for one household never removes a safety copy of another household.
func (k *keeping) into(values map[string]string) error {
	if len(k.all) == 0 {
		return nil
	}
	all, err := k.d.copies()
	if err != nil {
		return err
	}
	books, err := k.d.books()
	if err != nil {
		return err
	}
	bookOf := func(e entry) string { return cmp.Or(e.BookID, books.ActiveID, "default") }
	if k.replaces != nil {
		var stay []entry
		for _, old := range all {
			gone, err := k.replaces(old)
			if err != nil {
				return err
			}
			if gone {
				values[copyPrefix+old.ID] = ""
			} else {
				stay = append(stay, old)
			}
		}
		all = stay
	}
	addedByBook := make(map[string][]entry)
	for _, made := range k.all {
		bid := bookOf(made)
		addedByBook[bid] = append(addedByBook[bid], made)
	}
	keptIDs := make(map[string]bool, len(all)+len(k.all))
	existingByBook := make(map[string][]checkpoint.Checkpoint)
	for _, each := range all {
		bid := bookOf(each)
		if _, touched := addedByBook[bid]; !touched {
			keptIDs[each.ID] = true
			continue
		}
		existingByBook[bid] = append(existingByBook[bid], each.Checkpoint)
	}
	for bid, additions := range addedByBook {
		index := existingByBook[bid]
		most := max(checkpoint.MaxEntries, len(additions))
		for _, made := range additions {
			index, _ = checkpoint.Push(index, made.Checkpoint, most)
		}
		for _, c := range index {
			keptIDs[c.ID] = true
		}
	}
	var left []entry
	for _, each := range append(all, k.all...) {
		if keptIDs[each.ID] {
			left = append(left, each)
			continue
		}
		values[copyPrefix+each.ID] = ""
	}
	for id, raw := range k.raw {
		values[copyPrefix+id] = raw
	}
	values[copiesKey] = encode(left)
	return nil
}

// first returns the copy of the open workspace, or else the first one, or nil without any.
func (k *keeping) first() *settings.Copy {
	at := max(0, slices.IndexFunc(k.all, func(e entry) bool { return e.ID == k.main }))
	if len(k.all) == 0 {
		return nil
	}
	out := k.all[at].shown(workspace.Registry{})
	return &out
}

// kept returns a copy and its dataset.
func (d *Device) kept(copyID string) (entry, store.Dataset, error) {
	all, err := d.copies()
	if err != nil {
		return entry{}, store.Dataset{}, err
	}
	at := slices.IndexFunc(all, func(e entry) bool { return e.ID == copyID })
	if at < 0 {
		return entry{}, store.Dataset{}, kernel.ErrNotFound
	}
	raw, err := d.options.Drawer.Get(copyPrefix + copyID)
	if err != nil {
		return entry{}, store.Dataset{}, fmt.Errorf("read a copy: %w", err)
	}
	if raw == "" {
		return entry{}, store.Dataset{}, kernel.ErrNotFound
	}
	ds, err := store.Import([]byte(raw))
	if err != nil {
		return entry{}, store.Dataset{}, invalid("", settings.ProblemDamaged)
	}
	return all[at], ds, nil
}

// GoBack is that of settings.Files. A workspace that was removed is there again, beside the open one. It
// is not connected with a server until somebody asks for that.
func (d *Device) GoBack(ctx context.Context, copyID string) (settings.Copy, error) {
	var out settings.Copy
	err := d.do(ctx, "goBack", func() error {
		from, ds, err := d.kept(copyID)
		if err != nil {
			return err
		}
		books, err := d.books()
		if err != nil {
			return err
		}
		bookID, values, keep := cmp.Or(from.BookID, books.ActiveID), make(map[string]string), keeping{d: d, why: settings.CopyBack}
		if !books.Has(bookID) {
			if err := d.comesBack(bookID, ds, settings.ProblemCopyMembers); err != nil {
				return err
			}
			books = books.Add(bookID, free(books, from.Book)).SetColor(bookID, from.Color)
			values[booksKey], values[bookPrefix+bookID] = encode(books), bundled(nil, unconnected(ds))
			return d.save(values)
		}
		open := bookID == books.ActiveID
		before, err := d.dataset(bookID, open)
		if err != nil {
			return err
		}
		if err := d.guarded(open, before, ds, settings.ProblemCopyMembers); err != nil {
			return err
		}
		known, _ := books.Get(bookID)
		if err := keep.add(known, before, open); err != nil {
			return err
		}
		if err := keep.into(values); err != nil {
			return err
		}
		if open {
			err = d.enter(adopt(ds, before), values)
		} else {
			bundle, failed := d.bundle(bookID)
			if failed != nil {
				return failed
			}
			values[bookPrefix+bookID] = bundled(bundle, adopt(ds, before))
			err = d.save(values)
			delete(d.sizes, bookID)
		}
		if made := keep.first(); err == nil && made != nil {
			out = *made
		}
		return err
	})
	return out, err
}

// CopyFile is that of settings.Files.
func (d *Device) CopyFile(ctx context.Context, copyID string) (settings.File, error) {
	return ask(d, func() (settings.File, error) {
		from, ds, err := d.kept(copyID)
		if err != nil {
			return settings.File{}, err
		}
		left := d.fill(ctx, ds.Artifacts)
		data, err := store.Export(portable(ds))
		return settings.File{ID: newID(), Name: "cashflux-copy-" + from.At.Format(time.DateOnly) + ".json", Type: jsonType, Data: data, Left: left}, err
	})
}

// RemoveCopy is that of settings.Files.
func (d *Device) RemoveCopy(ctx context.Context, copyID string) error {
	return d.do(ctx, "removeCopy", func() error {
		all, err := d.copies()
		if err != nil {
			return err
		}
		left := slices.DeleteFunc(slices.Clone(all), func(e entry) bool { return e.ID == copyID })
		if len(left) == len(all) {
			return kernel.ErrNotFound
		}
		values := map[string]string{copyPrefix + copyID: "", copiesKey: ""}
		if len(left) > 0 {
			values[copiesKey] = encode(left)
		}
		return d.save(values)
	})
}

// StartSample is that of settings.Files.
func (d *Device) StartSample(ctx context.Context) (*settings.Copy, error) {
	var out *settings.Copy
	err := d.do(ctx, "startSample", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		before, err := d.open()
		if err != nil {
			return err
		}
		sample := store.SampleDatasetAt(d.app.ClockNow())
		sample.AuditEntries = nil
		if err := d.guarded(true, before, sample, settings.ProblemSampleMembers); err != nil {
			return err
		}
		if sample.KV == nil {
			sample.KV = make(map[string]string)
		}
		sample.KV[sampleKey] = "1"
		open, _ := books.Active()
		values, keep := make(map[string]string), keeping{d: d, why: settings.CopySample}
		if err := keep.add(open, before, true); err != nil {
			return err
		}
		if err := keep.into(values); err != nil {
			return err
		}
		out = keep.first()
		return d.enter(adopt(sample, before), values)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
