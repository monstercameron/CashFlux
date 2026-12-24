// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// originals are the reasons for a copy that is made before saved data is repaired, under the names that the
// checkpoints of earlier versions have for the repair. A repair that goes on in small steps has true: its
// newest copy replaces every earlier one.
var originals = map[settings.CopyWhy]bool{settings.CopyDebts: false, settings.CopyLateDebts: true}

// KeepCopy keeps a copy of the open household before its saved data is repaired. why is
// settings.CopyDebts or settings.CopyLateDebts. The copy stays until a person deletes it or a newer one
// that is made for the same reason has what it has.
//
// It returns kernel.ErrConflict, and leaves the copies as they were, when the household changed in the
// meantime: the copy is then not what is about to be repaired.
func (d *Device) KeepCopy(ctx context.Context, why settings.CopyWhy) (settings.Copy, error) {
	latest, known := originals[why]
	if !known {
		return settings.Copy{}, fmt.Errorf("keep the original: no repair is called %q: %w", why, kernel.ErrInvalid)
	}
	var out settings.Copy
	err := d.do(ctx, "keepCopy", func() error {
		books, err := d.books()
		if err != nil {
			return err
		}
		revision := d.app.Rev()
		here, err := d.open()
		if err != nil {
			return err
		}
		open, _ := books.Active()
		values, keep := make(map[string]string), keeping{d: d, why: why}
		if err := keep.add(open, here, true); err != nil {
			return err
		}
		if len(keep.all) == 0 {
			return kernel.ErrNotFound // an empty household has nothing to repair
		}
		made := &keep.all[0]
		made.Repair = string(why)
		keep.replaces = func(old entry) (bool, error) {
			if old.Repair != made.Repair || old.BookID != "" && old.BookID != made.BookID {
				return false, nil
			}
			if latest {
				return true, nil
			}
			raw, err := d.options.Drawer.Get(copyPrefix + old.ID)
			if err != nil {
				return false, fmt.Errorf("read a copy: %w", err)
			}
			return store.SameRecords([]byte(raw), []byte(keep.raw[made.ID])), nil
		}
		if err := keep.into(values); err != nil {
			return err
		}
		before := make(map[string]string, len(values))
		for name := range values {
			if before[name], err = d.options.Drawer.Get(name); err != nil {
				return fmt.Errorf("read the copies: %w", err)
			}
		}
		if err := d.save(values); err != nil {
			return err
		}
		if d.app.Rev() != revision {
			return errors.Join(kernel.ErrConflict, d.save(before))
		}
		out = *keep.first()
		return nil
	})
	return out, err
}
