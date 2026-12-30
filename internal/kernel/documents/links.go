// SPDX-License-Identifier: MIT

package documents

import (
	"errors"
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

// sumUp writes down what the transactions of an import say at the end of the command that added it. What a
// workflow did to them in that command is no change by a person (#805).
func sumUp(tx *kernel.Tx) error {
	documents, err := kernel.Deltas(tx, kernel.Documents)
	if err != nil {
		return err
	}
	rows, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	now, booked := map[string]domain.Transaction{}, map[string]bool{}
	for _, d := range rows {
		if d.After != nil {
			now[d.ID], booked[d.ID] = *d.After, d.Before == nil
		}
	}
	for _, d := range documents {
		if d.After == nil || d.After.Status != domain.DocImported {
			continue
		}
		in, err := open(tx, d.ID)
		if errors.Is(err, kernel.ErrNotFound) {
			continue // an earlier version added it
		}
		if err != nil {
			return err
		}
		added := d.Before == nil || d.Before.Status != domain.DocImported
		linked := false
		if added && in.live() {
			if linked, err = in.noteLinks(tx); err != nil {
				return err
			}
		}
		if in.live() && in.sumUp(now, func(id string) bool { return added || booked[id] }) || linked {
			if err := writeJSON(tx, linesName(in.ID), in.lines); err != nil {
				return err
			}
		}
	}
	return nil
}

// sumUp sums the given transactions up again, those that ours picks, and reports whether a sum changed.
func (in *imported) sumUp(now map[string]domain.Transaction, ours func(id string) bool) bool {
	changed := false
	for _, l := range in.lines {
		if l.Done == nil {
			continue
		}
		for id, before := range l.Done.Print {
			if t, ok := now[id]; ok && ours(id) && print(t) != before {
				l.Done.Print[id], changed = print(t), true
			}
		}
		for i := range l.Done.Divided {
			was := &l.Done.Divided[i]
			if t, ok := now[was.ID]; ok && ours(was.ID) && dividedPrint(t) != was.Print {
				was.Print, changed = dividedPrint(t), true
			}
		}
	}
	return changed
}

func notFound(importID string) error {
	return fmt.Errorf("%w: import %q", kernel.ErrNotFound, importID)
}
