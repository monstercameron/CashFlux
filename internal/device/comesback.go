// SPDX-License-Identifier: MIT

package device

import (
	"errors"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
)

// comesBack is guarded for a workspace that was removed from this device: its newest copy says who may do
// what in it. Without a copy that can be read, nobody here knows, and it is new.
func (d *Device) comesBack(bookID string, after store.Dataset, code string) error {
	all, err := d.copies()
	if err != nil {
		return err
	}
	all = slices.DeleteFunc(all, func(e entry) bool { return e.BookID != bookID })
	slices.Reverse(all) // the oldest is first, also of those from the same moment
	slices.SortStableFunc(all, func(a, b entry) int { return b.At.Compare(a.At) })
	for _, each := range all {
		_, before, err := d.kept(each.ID)
		var damaged *kernel.InvalidError
		if errors.Is(err, kernel.ErrNotFound) || errors.As(err, &damaged) {
			continue
		}
		if err != nil {
			return err
		}
		return d.guarded(false, before, after, code)
	}
	return nil
}
