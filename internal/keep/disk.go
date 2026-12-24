// SPDX-License-Identifier: MIT

// Package keep keeps the household on the device while somebody works on it. A Place is where it lies,
// and a Keeper decides when it is written, what happens when that fails, and what two open windows do.
//
// It has no browser code: a Disk brings the storage. formal/saved/Windows.tla is the model of the
// sequences here.
package keep

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Why a Disk did not write. Any other error is a failure without a name.
var (
	// ErrChanged means that a value is not the expected one.
	ErrChanged = errors.New("keep: somebody else has written")
	ErrFull    = errors.New("keep: there is no room")
	ErrRefused = errors.New("keep: the device refuses to keep it")
	ErrLocked  = errors.New("keep: the household is locked")
	// ErrNewer means that a newer version of CashFlux wrote a record. A Disk returns it in
	// Contents.Errors, and a Place for the whole household. This version may not write anything then.
	ErrNewer = errors.New("keep: saved by a newer version of CashFlux")
)

// Contents is what was read in one transaction.
type Contents struct {
	Values map[string]string
	// Errors say which records are there and cannot be read, and why.
	Errors map[string]error
	// Stored returns a record as it lies on the device, also one that cannot be read. It may be nil.
	Stored func(name string) (string, bool)
	// Source is what the Disk needs to recognise the records in Repair.
	Source any
}

// Disk is the device's storage. It encrypts what it writes.
type Disk interface {
	// Read returns these records, and those whose names begin with a prefix, from one transaction. It
	// fails when it cannot say what is there, and with ErrLocked while the household is locked.
	Read(ctx context.Context, names, prefixes []string) (Contents, error)
	// Write writes all values or none, and returns when they are on the device. An empty value deletes.
	// In the same transaction it compares what is there with expected, where "" stands for nothing, and
	// returns ErrChanged if they differ. If it cannot tell whether the values were written, it refuses
	// everything afterwards.
	Write(ctx context.Context, values, expected map[string]string) error
	// Repair is Write for records that cannot be read: it compares the records in same with those of
	// read as they lie on the device.
	Repair(ctx context.Context, values map[string]string, read Contents, same []string) error
}

// Named adds to an error of the browser's storage which of the errors above it is, going by the name
// that the browser gave it.
func Named(err error) error {
	if err == nil {
		return nil
	}
	for name, known := range map[string]error{
		"QuotaExceededError": ErrFull, "SecurityError": ErrRefused, "NotAllowedError": ErrRefused, "InvalidStateError": ErrRefused, "ReadOnlyError": ErrRefused,
	} {
		if strings.Contains(err.Error(), name) {
			return fmt.Errorf("%w: %w", known, err)
		}
	}
	return err
}
