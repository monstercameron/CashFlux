// SPDX-License-Identifier: MIT

package routines

import (
	"context"
	"errors"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/fileuse"
)

// moveFiles moves contents out of the records after a restore, or when a household is opened that was
// restored earlier. It comes last, because nothing else waits for it. What cannot be moved stays where it
// is and is tried again the next time the app looks for everything that is due.
func (r *Routines) moveFiles(ctx context.Context) {
	if r.o.MoveFiles == nil {
		return
	}
	moved, err := r.o.MoveFiles(ctx)
	if err != nil {
		r.o.Log.WarnContext(ctx, "some files stay in their records", "err", err)
	}
	if moved == 0 {
		return
	}
	r.o.Log.InfoContext(ctx, "files were moved out of their records", "files", moved)
	if err := r.o.Saving.Save(ctx); err != nil { // the Keeper tries again by itself
		r.o.Log.WarnContext(ctx, "the moved files are not saved yet", "err", err)
	}
}

// tidyFiles deletes stored file contents that this version kept and that no record, no undo and
// nothing else on the device names any more (#601). Contents from earlier versions stay until a
// person deletes them from Files.
//
// It runs from work, under the routines turn and window lock, after all changes are saved. When
// another window is open or the store is locked it leaves the day unmarked so the next look tries
// again; any other failure marks the day done so it does not keep scanning the device every minute.
func (r *Routines) tidyFiles(ctx context.Context, today string) {
	if r.host.Kernel.Files() == nil {
		r.markFilesTidied(today)
		return
	}
	n, err := r.host.Kernel.TidyFiles(ctx, r.namedFiles)
	switch {
	case err == nil:
		r.markFilesTidied(today)
		if n > 0 {
			r.o.Log.InfoContext(ctx, "stored files that nothing names were deleted", "files", n)
		}
	case errors.Is(err, kernel.ErrOpenElsewhere), errors.Is(err, atrest.ErrLocked),
		errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		r.o.Log.DebugContext(ctx, "tidying stored files waits", "err", err)
	case errors.Is(err, kernel.ErrNoFiles):
		r.markFilesTidied(today)
	default:
		r.markFilesTidied(today)
		r.o.Log.WarnContext(ctx, "stored files were not cleared up", "err", err)
	}
}

func (r *Routines) namedFiles(rd kernel.Reader) (map[string]bool, error) {
	uses, err := fileuse.Of(rd, r.host.Kernel.Now())
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(uses))
	for id := range uses {
		out[id] = true
	}
	return out, nil
}

func (r *Routines) markFilesTidied(today string) {
	r.mu.Lock()
	r.filesTidied = today
	r.mu.Unlock()
}
