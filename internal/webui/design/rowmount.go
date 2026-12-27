// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

var rowRoomStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("height: var(--row-room); pointer-events: none"))
}}

// mountPace configures progressive row mounting for a list.
// When initial <= 0, all rows mount synchronously.
type mountPace struct {
	initial int
	step    int
	delay   time.Duration
}

// versioned pairs a list snapshot with a generation counter that increments only when the caller's
// source getter re-evaluates. Progressive mounting slices the same snapshot with the same rev so
// already-mounted rows keep their DOM and closures untouched.
type versioned[T any] struct {
	value T
	rev   uint64
}

// rowEntry wraps a Row with its source generation.
type rowEntry struct {
	row Row
	rev uint64
}

func sameRowEntry(a, b rowEntry) bool {
	if a.rev != 0 && a.rev == b.rev {
		return true
	}
	return sameRow(a.row, b.row)
}

type entryRead struct{ rx.Read[rowEntry] }

func (r entryRead) Get(t *rx.Track) Row { return r.Read.Get(t).row }
func (r entryRead) Peek() Row           { return r.Read.Peek().row }

// rowMount progressively mounts rows in short slices so opening a list renders the first screenful
// quickly and yields between remaining rows. It expands immediately on print, Ctrl+F/Cmd+F,
// selection, "Show more", or keyboard navigation past the last mounted row.
type rowMount struct {
	ctx   context.Context
	limit *rowLimit
	pace  mountPace

	budget *rx.Signal[int]
	all    *rx.Signal[bool]

	rowsMemo   *rx.Memo[*versioned[[]Row]]
	groupsMemo *rx.Memo[*versioned[[]Group]]
	flat       *rx.Memo[[]rowEntry] // flatEntries, nil in a list with groups

	mu    sync.Mutex
	timer *time.Timer
}

func newRowMount(ctx context.Context, limit *rowLimit) *rowMount {
	m := &rowMount{ctx: ctx, limit: limit, pace: rowMountPace}
	if limit.Groups == nil {
		var rev uint64
		m.rowsMemo = rx.NewMemo(ctx, func(t *rx.Track) *versioned[[]Row] {
			rev++
			return &versioned[[]Row]{value: limit.Rows(t), rev: rev}
		})
	} else {
		var rev uint64
		m.groupsMemo = rx.NewMemo(ctx, func(t *rx.Track) *versioned[[]Group] {
			rev++
			return &versioned[[]Group]{value: limit.Groups(t), rev: rev}
		})
	}
	atOnce := m.pace.initial <= 0 || hasURLHash()
	m.all, m.budget = rx.New(atOnce), rx.New(m.pace.initial)
	if limit.Groups == nil {
		m.flat = memoEntries(ctx, m.flatEntries)
	}
	if atOnce {
		return m
	}
	recordLastRowMount(m)
	if m.pace.delay > 0 {
		context.AfterFunc(ctx, m.stop)
		rx.WatchSync(ctx, func(t *rx.Track) {
			if m.all.Get(t) || m.selecting(t) {
				m.stop()
				rx.AfterCommit(ctx, tryRestoreScroll)
				return
			}
			budget := m.budget.Get(t)
			total := m.totalShown(t)
			if budget >= total {
				m.stop()
				rx.AfterCommit(ctx, tryRestoreScroll)
				return
			}
			m.schedule()
		})
	}
	return m
}

func (m *rowMount) rows(t *rx.Track) []Row {
	if m.rowsMemo == nil {
		return nil
	}
	return m.rowsMemo.Get(t).value
}

func (m *rowMount) rowsRev(t *rx.Track) uint64 {
	if m.rowsMemo == nil {
		return 0
	}
	return m.rowsMemo.Get(t).rev
}

func (m *rowMount) groups(t *rx.Track) []Group {
	if m.groupsMemo == nil {
		return nil
	}
	return m.groupsMemo.Get(t).value
}

func (m *rowMount) groupsRev(t *rx.Track) uint64 {
	if m.groupsMemo == nil {
		return 0
	}
	return m.groupsMemo.Get(t).rev
}

func (m *rowMount) selecting(t *rx.Track) bool {
	return m.limit.Selection != nil && m.limit.Selection.active(t)
}

func (m *rowMount) capped(t *rx.Track) bool {
	return m.pace.initial > 0 && !m.all.Get(t) && !m.selecting(t)
}

// flatEntries returns the mounted slice of a flat list paired with its source rev.
func (m *rowMount) flatEntries(t *rx.Track) []rowEntry {
	snap := m.rowsMemo.Get(t)
	shown := m.limit.shown(t, "", snap.value)
	if m.capped(t) {
		if b := m.budget.Get(t); b < len(shown) {
			shown = shown[:max(0, b)]
		}
	}
	return wrapEntries(shown, snap.rev)
}

// groupEntries returns the mounted slice for one group paired with the groups source rev.
func (m *rowMount) groupEntries(t *rx.Track, groupID string) []rowEntry {
	snap := m.groupsMemo.Get(t)
	var rows []Row
	offset := 0
	found := false
	for _, g := range snap.value {
		if g.ID == groupID {
			rows = m.limit.shown(t, g.ID, g.Rows)
			found = true
			break
		}
		if !folded(m.limit.RowsOpts, g) {
			offset += len(m.limit.shown(t, g.ID, g.Rows))
		}
	}
	if !found || len(rows) == 0 {
		return nil
	}
	if m.capped(t) {
		avail := m.budget.Get(t) - offset
		if avail <= 0 {
			return nil
		}
		if avail < len(rows) {
			rows = rows[:avail]
		}
	}
	return wrapEntries(rows, snap.rev)
}

// groupFull returns the full row count of one group (for aria-setsize).
func (m *rowMount) groupFull(t *rx.Track, groupID string) int {
	for _, g := range m.groups(t) {
		if g.ID == groupID {
			return len(g.Rows)
		}
	}
	return 0
}

func (m *rowMount) totalShown(t *rx.Track) int {
	if m.limit.Groups == nil {
		return len(m.limit.shown(t, "", m.rows(t)))
	}
	total := 0
	for _, g := range m.groups(t) {
		if !folded(m.limit.RowsOpts, g) {
			total += len(m.limit.shown(t, g.ID, g.Rows))
		}
	}
	return total
}

// memoEntries keeps the entries of a list for its rows, their ids and the places of the focus. A list
// that was worked out again counts as changed: its rows are compared one by one afterwards.
func memoEntries(ctx context.Context, entries rx.Getter[[]rowEntry]) *rx.Memo[[]rowEntry] {
	return rx.NewMemoEqual(ctx, func(a, b []rowEntry) bool { return len(a) == 0 && len(b) == 0 }, entries)
}

func entryIDs(entries rx.Getter[[]rowEntry]) rx.Getter[[]string] {
	return func(t *rx.Track) []string {
		list := entries(t)
		ids := make([]string, len(list))
		for i, e := range list {
			ids[i] = e.row.ID
		}
		return ids
	}
}

// expandAll mounts all remaining rows immediately and reports whether any were still pending.
func (m *rowMount) expandAll() bool {
	if m.all.Peek() {
		return false
	}
	m.stop()
	m.all.Set(true)
	return true
}

// step advances the mount budget by pace.step rows.
func (m *rowMount) step() {
	if m.ctx.Err() != nil || m.all.Peek() {
		return
	}
	step := max(1, m.pace.step)
	next := m.budget.Peek() + step
	if next >= m.totalShown(rx.Untracked()) {
		m.all.Set(true)
		return
	}
	m.budget.Set(next)
}

func (m *rowMount) schedule() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.timer != nil || m.ctx.Err() != nil {
		return
	}
	m.timer = time.AfterFunc(m.pace.delay, func() {
		m.mu.Lock()
		m.timer = nil
		m.mu.Unlock()
		m.step()
	})
}

func (m *rowMount) stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
}

// listeners expands progressive rows immediately before printing or browser Ctrl+F / Cmd+F.
func (m *rowMount) listeners() h.Item {
	if m.pace.initial <= 0 {
		return h.Group()
	}
	return h.Group(
		h.OnWindow("beforeprint", func(h.Event) { m.expandAll() }),
		h.OnWindow("hashchange", func(h.Event) { m.expandAll() }),
		h.OnWindow("keydown", func(e h.Event) {
			if (e.CtrlKey() || e.MetaKey()) && !e.AltKey() && (e.Key() == "f" || e.Key() == "F") {
				m.expandAll()
			}
		}),
	)
}

func (m *rowMount) flatPending(t *rx.Track) int {
	if !m.capped(t) {
		return 0
	}
	shown := len(m.limit.shown(t, "", m.rows(t)))
	return max(0, shown-max(0, m.budget.Get(t)))
}

func (m *rowMount) groupPending(t *rx.Track, groupID string) int {
	if !m.capped(t) {
		return 0
	}
	offset := 0
	for _, g := range m.groups(t) {
		shown := len(m.limit.shown(t, g.ID, g.Rows))
		if g.ID == groupID {
			if shown == 0 {
				return 0
			}
			mounted := min(shown, max(0, m.budget.Get(t)-offset))
			return max(0, shown-mounted)
		}
		if !folded(m.limit.RowsOpts, g) {
			offset += shown
		}
	}
	return 0
}

// pendingSpacer reserves approximate vertical height for rows not yet mounted so scrollHeight
// and content below the list do not jump as progressive mounting steps forward.
func (m *rowMount) pendingSpacer(o RowsOpts, pending rx.Getter[int]) h.Node {
	if m.pace.initial <= 0 {
		return h.Fragment()
	}
	unit := 4.0
	if o.Abreast || o.Plain {
		unit = 2.75
	}
	return h.If(func(t *rx.Track) bool { return pending(t) > 0 }, func(context.Context) h.Node {
		return h.Div(rowRoomStyle.Sheet(), h.Data("row-room", ""), h.Aria("hidden", "true"),
			css.BindProp("--row-room", func(t *rx.Track) string {
				return fmt.Sprintf("%.2frem", float64(max(0, pending(t)))*unit)
			}))
	})
}

func wrapEntries(rows []Row, rev uint64) []rowEntry {
	if len(rows) == 0 {
		return nil
	}
	out := make([]rowEntry, len(rows))
	for i, r := range rows {
		out[i] = rowEntry{row: r, rev: rev}
	}
	return out
}
