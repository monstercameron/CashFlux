// SPDX-License-Identifier: MIT

package artifactstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// older is what SealOlder still has to do.
type older struct {
	listed bool
	ids    []string
}

// SealOlder stores one file of an early version the way that new ones are stored, and reports whether there
// are more. It covers every household on the device. Whoever calls it leaves some time between two files,
// calls it from one place at a time, and calls it again as long as there are more.
//
// It goes in the steps of formal/artifacts/Older.tla: the sealed contents are written beside the old ones,
// read back, opened and compared, and only then take their place, in one step and if nobody has written the
// file since. So the app can end at any point. Until the last step the file is what it was, and for whoever
// lists the files it stays the same afterwards.
//
// While the app is locked, or a file is being added or deleted, it does nothing and there is more to do. A
// file that cannot be stored anew stays as it is until the app is opened again.
func (f *Files) SealOlder(ctx context.Context) (more bool, err error) {
	if err := f.await(ctx); err != nil {
		return true, err
	}
	if !f.older.listed {
		objects, err := f.Disk.List()
		if err != nil {
			return false, fmt.Errorf("artifactstore: list the files: %w", err)
		}
		for id, object := range objects {
			if object.MIME != EncryptedMIME && object.Size > 0 { // nothing is in the others
				f.older.ids = append(f.older.ids, id)
			}
		}
		slices.Sort(f.older.ids)
		f.older.listed = true
	}
	if len(f.older.ids) == 0 {
		return false, nil
	}
	id := f.older.ids[0]
	err = f.sealOlder(ctx, id)
	if errors.Is(err, atrest.ErrLocked) || errors.Is(err, kernel.ErrBusy) || ctx.Err() != nil {
		return true, ctx.Err()
	}
	f.older.ids = f.older.ids[1:]
	return len(f.older.ids) > 0, err
}

func (f *Files) sealOlder(ctx context.Context, id string) error {
	for range tries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.writes.Load() > 0 {
			return fmt.Errorf("%w (file %q)", kernel.ErrBusy, id)
		}
		old, err := f.Disk.Read(id)
		if err != nil {
			return fmt.Errorf("artifactstore: read %s: %w", id, err)
		}
		if old == nil || old.MIME == EncryptedMIME {
			return nil // somebody deleted it or stored it anew
		}
		next := *old
		switch opened, err := f.beside(id, old); {
		case err != nil:
			return err
		case opened:
			next.MIME, next.Data, next.Sealed = EncryptedMIME, old.Sealed, nil
		default:
			if next.Sealed, err = seal(f.Cipher, id, old.MIME, old.Data); err != nil {
				return err
			}
		}
		done, err := f.Disk.Swap(id, old, &next)
		if err != nil {
			return fmt.Errorf("artifactstore: store %s anew: %w", id, err)
		}
		if done && next.MIME == EncryptedMIME {
			return nil
		}
	}
	return fmt.Errorf("artifactstore: %s does not come back as it was stored anew", id)
}

// beside reports whether what was read from the disk has the same contents sealed beside it.
func (f *Files) beside(id string, old *Object) (bool, error) {
	if old.Sealed == nil {
		return false, nil
	}
	mime, data, err := unseal(f.Cipher, id, old.Sealed)
	if errors.Is(err, atrest.ErrLocked) {
		return false, err
	}
	return err == nil && mime == old.MIME && bytes.Equal(data, old.Data), nil
}
