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
func (d *Device) Save(ctx context.Context) (bool, error) {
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
	if through == d.savedThrough {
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
	if err := d.save(map[string]string{datasetKey: string(raw)}); err != nil {
		return false, err
	}
	d.savedThrough = through
	if err := d.app.Store().PruneChanges(through); err != nil {
		// It is saved. The journal stays longer than it has to, until the next time.
		d.app.Log().WarnContext(ctx, "release the saved changes", "err", err)
	}
	return true, nil
}
