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
	return d.keep(ctx, false, func(dataset []byte) error { return d.save(map[string]string{datasetKey: string(dataset)}) })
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
