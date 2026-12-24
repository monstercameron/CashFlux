// SPDX-License-Identifier: MIT

package appstate

import "github.com/monstercameron/CashFlux/internal/store"

// CursorPoint captures the store change cursor and App revision together.
type CursorPoint struct {
	Cursor uint64
	Rev    uint64
}

// CursorPoint returns the current store change cursor and App revision.
func (a *App) CursorPoint() (CursorPoint, error) {
	c, err := a.store.ChangeCursor()
	if err != nil {
		return CursorPoint{}, err
	}
	return CursorPoint{Cursor: c, Rev: a.Rev()}, nil
}

// CursorMoved reports whether the store change cursor or App revision differs from pt,
// or if reading the cursor fails.
func (a *App) CursorMoved(pt CursorPoint) bool {
	c, err := a.store.ChangeCursor()
	return err != nil || c != pt.Cursor || a.Rev() != pt.Rev
}

// OutboundChangesSince returns outbound changes committed after cursor, or whole=true
// when reading fails.
func (a *App) OutboundChangesSince(cursor uint64) ([]store.RecordChange, bool) {
	curNow, err := a.store.ChangeCursor()
	if err != nil {
		return nil, true
	}
	if curNow == cursor {
		return nil, false
	}
	_, ch, err := a.store.ChangesSince(cursor)
	if err != nil {
		return nil, true
	}
	return ChangesForOthers(ch), false
}

// CheckOutboundClean returns store.ErrStaleCommit when any outbound change occurred after cursor
// or when reading the store cursor fails.
func (a *App) CheckOutboundClean(cursor uint64) error {
	if outbound, whole := a.OutboundChangesSince(cursor); whole || len(outbound) > 0 {
		return store.ErrStaleCommit
	}
	return nil
}

// AdvanceCursorPastLocalWrites returns the current store cursor when only device-local
// writes occurred after after; otherwise it returns after unchanged.
func (a *App) AdvanceCursorPastLocalWrites(after uint64) uint64 {
	curNow, err := a.store.ChangeCursor()
	if err != nil || curNow == after {
		return after
	}
	_, ch, err := a.store.ChangesSince(after)
	if err != nil || len(ChangesForOthers(ch)) > 0 {
		return after
	}
	return curNow
}

// BaseCursorIfClean returns the current change cursor if checkWaiting is false or no
// changes occurred after hydratedCursor; otherwise it reports waiting=true.
func (a *App) BaseCursorIfClean(hydratedCursor uint64, checkWaiting bool) (base uint64, waiting bool, err error) {
	base, err = a.store.ChangeCursor()
	if err != nil {
		return 0, false, err
	}
	if !checkWaiting || base == hydratedCursor {
		return base, false, nil
	}
	_, ch, err := a.store.ChangesSince(hydratedCursor)
	if err != nil || len(ch) > 0 {
		return 0, true, nil
	}
	return base, false, nil
}

// ImportJSONWithBlobsNow reads the current change cursor and runs ImportJSONWithBlobsAt
// against it in the same SQLite transaction.
func (a *App) ImportJSONWithBlobsNow(data []byte) (uint64, error) {
	base, err := a.store.ChangeCursor()
	if err != nil {
		return 0, err
	}
	return a.ImportJSONWithBlobsAt(data, base)
}

// ExportRedactedWithCursor captures the cursor and revision first, then exports the
// redacted dataset JSON. Any local edit occurring during or after export leaves the
// store cursor above the returned point so a later ImportJSONWithBlobsAt refuses to
// replace it.
func (a *App) ExportRedactedWithCursor() ([]byte, CursorPoint, error) {
	pt, err := a.CursorPoint()
	if err != nil {
		return nil, CursorPoint{}, err
	}
	data, err := a.ExportJSONRedacted()
	if err != nil {
		return nil, CursorPoint{}, err
	}
	return data, pt, nil
}

// ApplyAndChangesThrough runs write and returns its exact post-write cursor, the App
// revision, and (when capture is true) the committed changes in (from..cursor].
// wrote is false when write itself failed so callers never mistake a rejected write
// for a post-write capture error.
func (a *App) ApplyAndChangesThrough(from uint64, capture bool, write func() (uint64, error)) (after, rev uint64, records []store.RecordChange, wrote bool, err error) {
	after, err = write()
	if err != nil {
		return 0, 0, nil, false, err
	}
	rev = a.Rev()
	if !capture {
		return after, rev, nil, true, nil
	}
	after, records, err = a.ChangesThrough(from, after)
	return after, rev, records, true, err
}

// ChangesThrough reads committed changes after from. When exact > 0 and newer writes
// have landed since exact, it returns only the records through exact so undo baselines
// never swallow concurrent local edits.
func (a *App) ChangesThrough(from, exact uint64) (uint64, []store.RecordChange, error) {
	target, records, err := a.store.ChangesSince(from)
	if err != nil || exact == 0 || target == exact {
		return target, records, err
	}
	if exact <= from {
		return exact, nil, nil
	}
	var out []store.RecordChange
	through := from
	for through < exact {
		page, pageErr := a.store.CaptureChanges(through, exact, 64)
		if pageErr != nil {
			return 0, nil, pageErr
		}
		out = append(out, page.Changes...)
		if page.Through <= through {
			break
		}
		through = page.Through
	}
	return exact, out, nil
}
