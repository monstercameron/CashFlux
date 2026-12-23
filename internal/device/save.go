// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"errors"
	"fmt"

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
// What is saved is released from the store's journal of changes. Whoever reads the journal later from
// an earlier place gets store.ErrCaptureExpired and has to read everything.
//
// When the Drawer is a Recorder, only the changes are written, unless it asks for the whole household.
func (d *Device) Save(ctx context.Context) (bool, error) {
	if done, wrote, err := d.saveChanges(ctx); done || err != nil {
		return wrote, err
	}
	return d.keep(ctx, false, func(dataset []byte) error { return d.save(map[string]string{datasetKey: string(dataset)}) })
}

// Recorder is a Drawer that can keep changes beside the household, because writing a large one takes long.
type Recorder interface {
	Drawer
	// Add keeps changes of the household that was read or written last, all of them or none. False means that
	// nothing was written, because it needs the whole household now. Errors are those of Set.
	Add(changes []store.RecordChange) (bool, error)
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
	if changes = store.CoalesceChanges(changes); len(changes) > 0 {
		if wrote, err = to.Add(changes); err != nil || !wrote {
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
	_, err := d.keep(ctx, true, write)
	return err
}

func (d *Device) keep(ctx context.Context, anyway bool, write func(dataset []byte) error) (bool, error) {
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
	ds, err := d.open()
	if err != nil {
		return false, err
	}
	raw, err := store.Export(ds)
	if err != nil {
		return false, fmt.Errorf("save the household: %w", err)
	}
	if err := write(raw); err != nil {
		return false, err
	}
	d.release(ctx, through)
	return true, nil
}
