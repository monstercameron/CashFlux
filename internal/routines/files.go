// SPDX-License-Identifier: MIT

package routines

import (
	"context"
	"errors"

	"github.com/monstercameron/CashFlux/internal/atrest"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/fileuse"
)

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
