// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// What a Drawer returns besides ErrNoRoom when it did not write.
var (
	// ErrRefused means that the browser does not let the app keep anything.
	ErrRefused = errors.New("device: the browser refuses to keep it")
	// ErrElsewhere means that another window has written one of the values since this one read or wrote
	// it. Only the Drawer can tell, in the same transaction as the write.
	ErrElsewhere = errors.New("device: another window has written in the meantime")
)

// Why the device did not keep something, besides settings.ProblemNoRoom.
const (
	ProblemRefused   = "device.problem.refused"
	ProblemElsewhere = "device.problem.elsewhere"
)

// Save writes the open household to the device. It returns false when nothing has changed since the
// last time. An error that a person can do something about is a kernel.InvalidError with
// settings.ProblemNoRoom, ProblemRefused or ProblemElsewhere, and the next Save tries again.
//
// When Options.KeepUnsent is set and sync is active for the open household, the outbound changes
// since the previous save are written in the same atomic Drawer.Set call as the household itself.
//
// What is saved is released from the store's journal of changes. Whoever reads the journal later from
// an earlier place gets store.ErrCaptureExpired and has to read everything.
//
// When the Drawer is a Recorder, only the changes are written, unless it asks for the whole household
// or sync needs to write an unsent batch atomically alongside the household.
func (d *Device) Save(ctx context.Context) (bool, error) {
	if done, wrote, err := d.saveChanges(ctx); done || err != nil {
		return wrote, err
	}
	return d.keep(ctx, false, true, func(dataset []byte, values map[string]string) error {
		values[datasetKey] = string(dataset)
		return d.save(values)
	})
}

// Recorder is a Drawer that can keep changes beside the household, because writing a large one takes long.
type Recorder interface {
	Drawer
	// Add keeps changes of the household that was read or written last, all of them or none. False means that
	// nothing was written, because it needs the whole household now. Errors are those of Set.
	Add(changes []store.RecordChange) (bool, error)
}

// ValuesRecorder is a Recorder that can write extra values in the same transaction as changes.
type ValuesRecorder interface {
	Recorder
	// AddWith keeps changes together with values in one transaction. False means nothing was written.
	AddWith(changes []store.RecordChange, values map[string]string) (bool, error)
}

// saveChanges is Save for what has changed. done is false when the whole household has to be written.
func (d *Device) saveChanges(ctx context.Context) (done, wrote bool, err error) {
	to, ok := d.options.Drawer.(Recorder)
	if !ok {
		return false, false, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, false, err
	}
	through, changes, err := d.app.Store().ChangesSince(d.savedThrough)
	if errors.Is(err, store.ErrCaptureExpired) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("save the household: %w", err)
	}
	changes = store.CoalesceChanges(changes)
	if slices.ContainsFunc(changes, tookContentsOut) {
		return false, false, nil // beside the household, the change would hold the contents once more
	}
	if len(changes) > 0 {
		values := map[string]string{}
		if d.options.KeepUnsent != nil {
			if outbound := appstate.ChangesForOthers(changes); len(outbound) > 0 {
				books, bErr := d.books()
				if bErr != nil {
					return false, false, nil
				}
				release, kErr := d.options.KeepUnsent(books.ActiveID, outbound, false, values)
				if kErr != nil {
					return false, false, kErr
				}
				defer release()
			}
		}
		if len(values) > 0 {
			rec, ok := to.(ValuesRecorder)
			if !ok {
				// Drawer cannot write unsent values alongside journal changes: write household + UnsentBook atomically in keep().
				return false, false, nil
			}
			if wrote, err = rec.AddWith(changes, values); err != nil || !wrote {
				return false, false, refused(err)
			}
		} else if wrote, err = to.Add(changes); err != nil || !wrote {
			return false, false, refused(err)
		}
	}
	if through != d.savedThrough {
		d.release(ctx, through)
	}
	return true, wrote, nil
}

// Hand gives write the open household, whether or not it has changed. When write returns no error, the
// household counts as saved.
func (d *Device) Hand(ctx context.Context, write func(dataset []byte) error) error {
	if write == nil {
		return errors.New("device: nobody takes the household")
	}
	_, err := d.keep(ctx, true, false, func(dataset []byte, _ map[string]string) error { return write(dataset) })
	return err
}

func (d *Device) keep(ctx context.Context, anyway, recordUnsent bool, write func(dataset []byte, values map[string]string) error) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	// The place comes first: a change that arrives while the household is read is then saved again next
	// time, and never taken for saved.
	through, err := d.app.Store().ChangeCursor()
	if err != nil {
		return false, fmt.Errorf("save the household: %w", err)
	}
	if through == d.savedThrough && !anyway {
		return false, nil
	}
	values := make(map[string]string, 2)
	if recordUnsent && d.options.KeepUnsent != nil {
		changes, whole, capErr := d.captureUnsent(through)
		if capErr != nil {
			return false, capErr
		}
		books, bErr := d.books()
		if bErr != nil {
			return false, bErr
		}
		release, kErr := d.options.KeepUnsent(books.ActiveID, changes, whole, values)
		if kErr != nil {
			return false, kErr
		}
		defer release()
	}
	ds, err := d.open()
	if err != nil {
		return false, err
	}
	raw, err := store.Export(ds)
	if err != nil {
		return false, fmt.Errorf("save the household: %w", err)
	}
	if err := write(raw, values); err != nil {
		return false, err
	}
	d.release(ctx, through)
	return true, nil
}

// captureUnsent returns outbound household changes between d.savedThrough and through.
// Caller must hold d.mu.
func (d *Device) captureUnsent(through uint64) ([]store.RecordChange, bool, error) {
	if through == d.savedThrough {
		return nil, false, nil
	}
	_, changes, err := d.app.Store().ChangesSince(d.savedThrough)
	if errors.Is(err, store.ErrCaptureExpired) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("capture household changes: %w", err)
	}
	return appstate.ChangesForOthers(changes), false, nil
}

// ExportForSync exports the open household for sync only when expectedBookID is still the active
// local household, serialized with OpenBook under d.mu.
func (d *Device) ExportForSync(expectedBookID string) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	books, err := d.books()
	if err != nil {
		return nil, err
	}
	if expectedBookID != "" && books.ActiveID != expectedBookID {
		return nil, ErrBookChanged
	}
	return d.app.ExportJSONForOthers()
}

// ApplySync applies received remote changes to expectedBookID and saves the resulting household
// durably to the drawer BEFORE returning, without recording the received changes as unsent.
// If another household is open, returns ErrBookChanged; if unsaved local changes exist or
// checkWaiting reports pending unsent batches, returns ErrUnsaved.
func (d *Device) ApplySync(ctx context.Context, expectedBookID string, checkWaiting func() bool, apply func() error) error {
	if apply == nil {
		return errors.New("device: nobody applies the sync")
	}
	_, err := d.applySync(ctx, expectedBookID, checkWaiting, apply, nil, nil, nil)
	return err
}

// ApplySyncAt is ApplySync gated on the store's change cursor still equalling base inside the
// same SQLite transaction. apply must return store.ErrStaleCommit when a local commit intervened
// and otherwise return the exact in-transaction post-write cursor so concurrent local edits are
// never swallowed into savedThrough or pruned from the change journal.
func (d *Device) ApplySyncAt(ctx context.Context, expectedBookID string, checkWaiting func() bool, apply func(base uint64) (uint64, error)) error {
	if apply == nil {
		return errors.New("device: nobody applies the sync")
	}
	_, err := d.applySync(ctx, expectedBookID, checkWaiting, nil, apply, nil, nil)
	return err
}

// ApplySyncSnapshotAt is ApplySyncAt for an incoming whole copy. When snapshotJSON would remove
// or turn back records in the open household, a CopyReplaced safety copy is written in the same
// atomic drawer save and the count of affected entries is returned. with is what sync saves about the copy;
// it is in the same save, so that a close never leaves one of them without the other.
func (d *Device) ApplySyncSnapshotAt(ctx context.Context, expectedBookID string, checkWaiting func() bool, snapshotJSON []byte, with map[string]string, apply func(base uint64) (uint64, error)) (int, error) {
	if apply == nil {
		return 0, errors.New("device: nobody applies the sync")
	}
	return d.applySync(ctx, expectedBookID, checkWaiting, nil, apply, snapshotJSON, with)
}

func (d *Device) applySync(ctx context.Context, expectedBookID string, checkWaiting func() bool, apply func() error, applyAt func(base uint64) (uint64, error), snapshotJSON []byte, with map[string]string) (int, error) {
	d.mu.Lock()
	books, err := d.books()
	if err != nil {
		d.mu.Unlock()
		return 0, err
	}
	if expectedBookID != "" && books.ActiveID != expectedBookID {
		d.mu.Unlock()
		return 0, ErrBookChanged
	}
	cur, err := d.app.Store().ChangeCursor()
	if err != nil {
		d.mu.Unlock()
		return 0, err
	}
	if cur != d.savedThrough {
		d.mu.Unlock()
		return 0, ErrUnsaved
	}
	if checkWaiting != nil && checkWaiting() {
		d.mu.Unlock()
		return 0, ErrUnsaved
	}
	// Keep a rollback copy so if writing to the drawer fails, in-memory SQLite stays
	// consistent with what is on disk.
	beforeDS, err := d.open()
	if err != nil {
		d.mu.Unlock()
		return 0, err
	}
	beforeRaw, err := store.Export(beforeDS)
	if err != nil {
		d.mu.Unlock()
		return 0, fmt.Errorf("snapshot household before sync apply: %w", err)
	}
	replaced := 0
	if len(snapshotJSON) > 0 && !contentsOf(beforeDS).bare {
		replaced, err = store.ReplacedRecordCount(beforeRaw, snapshotJSON)
		if err != nil {
			d.mu.Unlock()
			return 0, fmt.Errorf("compare incoming sync copy: %w", err)
		}
	}
	rollbackIfUnchanged := func(expected uint64) {
		// Roll back in-memory state only if no other command committed while apply/export/save
		// ran; otherwise leave the household in memory and d.savedThrough where it was so the
		// next Save persists everything without losing the concurrent edit.
		if curNow, cErr := d.app.Store().ChangeCursor(); cErr == nil && curNow == expected {
			_ = d.app.OpenJSON(beforeRaw)
			if cur2, rErr := d.app.Store().ChangeCursor(); rErr == nil {
				d.savedThrough = cur2
			}
		}
	}
	var after uint64
	if applyAt != nil {
		after, err = applyAt(cur)
		if errors.Is(err, store.ErrStaleCommit) {
			rollbackIfUnchanged(cur)
			d.mu.Unlock()
			return 0, ErrUnsaved
		}
		if err != nil {
			rollbackIfUnchanged(cur)
			d.mu.Unlock()
			return 0, err
		}
	} else {
		if err := apply(); err != nil {
			rollbackIfUnchanged(cur)
			d.mu.Unlock()
			return 0, err
		}
		after, err = d.app.Store().ChangeCursor()
		if err != nil {
			rollbackIfUnchanged(cur)
			d.mu.Unlock()
			return 0, err
		}
	}
	ds, err := d.open()
	if err != nil {
		rollbackIfUnchanged(after)
		d.mu.Unlock()
		return 0, err
	}
	raw, err := store.Export(ds)
	if err != nil {
		rollbackIfUnchanged(after)
		d.mu.Unlock()
		return 0, fmt.Errorf("export received household: %w", err)
	}
	values := map[string]string{datasetKey: string(raw)}
	maps.Copy(values, with)
	if replaced > 0 {
		open, _ := books.Active()
		if err := d.stageReplacedSyncCopy(open, beforeDS, replaced, values); err != nil {
			rollbackIfUnchanged(after)
			d.mu.Unlock()
			return 0, fmt.Errorf("keep replaced sync copy: %w", err)
		}
	}
	var release func()
	if applyAt != nil && d.options.KeepUnsent != nil {
		// If a local edit committed after applyAt's SQLite transaction, include it in unsent
		// in the same save so even a crash before the next Save cannot leave it in dataset alone.
		if curNow, cErr := d.app.Store().ChangeCursor(); cErr != nil {
			rollbackIfUnchanged(after)
			d.mu.Unlock()
			return 0, cErr
		} else if curNow != after {
			changes, whole, capErr := d.captureUnsentFrom(after)
			if capErr != nil {
				rollbackIfUnchanged(after)
				d.mu.Unlock()
				return 0, capErr
			}
			if whole || len(changes) > 0 {
				var kErr error
				release, kErr = d.options.KeepUnsent(books.ActiveID, changes, whole, values)
				if kErr != nil {
					rollbackIfUnchanged(after)
					d.mu.Unlock()
					return 0, kErr
				}
			}
		}
	}
	if err := d.save(values); err != nil {
		if release != nil {
			release()
		}
		rollbackIfUnchanged(after)
		d.mu.Unlock()
		return 0, err
	}
	if release != nil {
		release()
	}
	d.took(ctx, after)
	d.mu.Unlock()
	// Notify pages (Keeper ignores CommandFollow because the household is already saved on disk).
	d.tell(ctx, kernel.Receipt{Command: CommandFollow, At: d.app.ClockNow(), Whole: true})
	return replaced, nil
}

// captureUnsentFrom returns outbound household changes strictly after from.
// Caller must hold d.mu.
func (d *Device) captureUnsentFrom(from uint64) ([]store.RecordChange, bool, error) {
	_, changes, err := d.app.Store().ChangesSince(from)
	if errors.Is(err, store.ErrCaptureExpired) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("capture household changes: %w", err)
	}
	return appstate.ChangesForOthers(changes), false, nil
}
