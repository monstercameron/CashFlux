// SPDX-License-Identifier: MIT

package documents

import (
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// noticeDeleted writes down when a transaction that a line of a file stands for was deleted, whichever
// area did it. The next file with that line then asks instead of booking it again.
func noticeDeleted(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	gone := slices.DeleteFunc(deltas, func(d kernel.Delta[domain.Transaction]) bool { return d.After != nil || d.Before == nil })
	if len(gone) == 0 {
		return nil
	}
	all, old, err := heads(tx)
	if err != nil {
		return err
	}
	memory, err := remember(tx, all, old)
	if err != nil {
		return err
	}
	for _, d := range gone {
		if !memory.known[d.ID] {
			continue
		}
		if text, _, err := kernel.Value(tx, kernel.Values, importtrail.Name(d.ID)); err != nil || text != "" {
			if err != nil {
				return err
			}
			continue // It was merged, and the command said into which.
		}
		text, err := importtrail.Gone{At: tx.Now()}.Text()
		if err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.Values, importtrail.Name(d.ID), text); err != nil {
			return err
		}
	}
	return nil
}

func notFound(importID string) error {
	return fmt.Errorf("%w: import %q", kernel.ErrNotFound, importID)
}
