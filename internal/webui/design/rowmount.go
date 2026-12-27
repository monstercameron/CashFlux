// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// rowNearWindow is how close a pending row spacer must come to the viewport before more rows
// mount immediately.
const rowNearWindow = "200px 0px"

var rowRoomStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(
		css.Decls("height: var(--row-room); pointer-events: none"),
		css.Container("(max-width: 36.99rem)", css.Decls("height: var(--row-room-narrow, var(--row-room))")),
	)
}}

// mountPace configures progressive row mounting for a list.
// When initial <= 0, all rows mount synchronously.
type mountPace struct {
	initial   int
	step      int
	delay     time.Duration
	idleDelay time.Duration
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

// groupSpan holds one group's precomputed slice and cumulative row offset for the current snapshot.
type groupSpan struct {
	id     string
	rows   []Row
	offset int
	full   int
	folded bool
}

// groupPlan precomputes per-group offsets and shown slices once per snapshot/limit change so
// progressive mounting steps do O(1) lookups per group instead of O(G^2) scans.
type groupPlan struct {
	rev   uint64
	total int
	list  []groupSpan
	byID  map[string]int
}

// rowMount progressively mounts rows in short slices so opening a list renders the first screenful
// quickly and yields between remaining rows. It expands immediately on print, Ctrl+F/Cmd+F,
// selection, "Show more", or keyboard navigation past the last mounted row.
type rowMount struct {
	ctx   context.Context
	limit *rowLimit
	pace  mountPace

	budget *rx.Signal[int]
	all    *rx.Signal[bool]
	// rowPx is the average measured height in px of mounted rows; 0 uses the fallback rem estimate.
	rowPx *rx.Signal[float64]

	rowsMemo     *rx.Memo[*versioned[[]Row]]
	groupsMemo   *rx.Memo[*versioned[[]Group]]
	plan         *rx.Memo[*groupPlan] // nil in a flat list
	firstPending *rx.Memo[string]     // id of first group with pending rows, nil in flat list
	flat         *rx.Memo[[]rowEntry] // flatEntries, nil in a list with groups

	pacer pacer

	nearMu      sync.Mutex
	nearCount   int
	idleMode    bool
	painted     bool
	paintQueued bool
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
		m.plan = rx.NewMemo(ctx, m.buildGroupPlan)
	}
	atOnce := m.pace.initial <= 0 || hasURLHash()
	m.all, m.budget, m.rowPx = rx.New(atOnce), rx.New(m.pace.initial), rx.New(0.0)
	if limit.Groups == nil {
		m.flat = memoEntries(ctx, m.flatEntries)
	} else {
		m.firstPending = rx.NewMemo(ctx, m.calcFirstPending)
	}
	if atOnce {
		return m
	}
	recordLastRowMount(m)
	if m.pace.delay == 0 {
		rx.AfterCommit(ctx, m.measure)
		return m
	}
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
		m.scheduleAfterPaint()
	})
	return m
}

func (m *rowMount) scheduleAfterPaint() {
	m.nearMu.Lock()
	painted := m.painted
	queued := m.paintQueued
	if !painted && !queued {
		m.paintQueued = true
	}
	m.nearMu.Unlock()
	if painted {
		m.schedule()
		return
	}
	if queued {
		return
	}
	stopgap.AfterFirstPaint(m.ctx, func() {
		if m.ctx.Err() != nil {
			return
		}
		m.nearMu.Lock()
		m.painted = true
		m.nearMu.Unlock()
		if m.rowPx.Peek() == 0 {
			m.measure()
		}
		if !m.all.Peek() && m.budget.Peek() < m.totalShown(rx.Untracked()) {
			m.schedule()
		}
	})
}

var measureRowHeightFn = defaultMeasureRowHeight

// defaultMeasureRowHeight computes the average height of already-mounted top-level rows from their
// parent row-list containers, costing one rect read per mounted group instead of per row.
func defaultMeasureRowHeight(list *h.ElRef, mounted int) float64 {
	if list == nil || mounted <= 0 || !list.IsConnected() {
		return 0
	}
	var total float64
	for _, ul := range list.FindAll("ul[data-row-list]") {
		if height := ul.BoundingRect().Height; height > 0 {
			total += height
		}
	}
	if total <= 0 {
		return 0
	}
	return total / float64(mounted)
}

func (m *rowMount) measure() {
	if m.ctx.Err() != nil || m.all.Peek() || m.rowPx.Peek() > 0 {
		return
	}
	total := m.totalShown(rx.Untracked())
	budget := max(0, m.budget.Peek())
	if total <= budget || budget <= 0 {
		return
	}
	if avg := measureRowHeightFn(m.limit.list, budget); avg > 0 && math.Abs(avg-m.rowPx.Peek()) > 0.5 {
		m.rowPx.Set(avg)
	}
}

func (m *rowMount) buildGroupPlan(t *rx.Track) *groupPlan {
	snap := m.groupsMemo.Get(t)
	list := make([]groupSpan, len(snap.value))
	byID := make(map[string]int, len(snap.value))
	offset := 0
	for i, g := range snap.value {
		isFolded := folded(m.limit.RowsOpts, g)
		shown := m.limit.shown(t, g.ID, g.Rows)
		list[i] = groupSpan{id: g.ID, rows: shown, offset: offset, full: len(g.Rows), folded: isFolded}
		if _, exists := byID[g.ID]; !exists {
			byID[g.ID] = i
		}
		if !isFolded {
			offset += len(shown)
		}
	}
	return &groupPlan{rev: snap.rev, total: offset, list: list, byID: byID}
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
	plan := m.plan.Get(t)
	idx, ok := plan.byID[groupID]
	if !ok {
		return nil
	}
	span := plan.list[idx]
	rows := span.rows
	if len(rows) == 0 {
		return nil
	}
	if m.capped(t) {
		avail := m.budget.Get(t) - span.offset
		if avail <= 0 {
			return nil
		}
		if avail < len(rows) {
			rows = rows[:avail]
		}
	}
	return wrapEntries(rows, plan.rev)
}

// groupFull returns the full row count of one group (for aria-setsize).
func (m *rowMount) groupFull(t *rx.Track, groupID string) int {
	plan := m.plan.Get(t)
	if idx, ok := plan.byID[groupID]; ok {
		return plan.list[idx].full
	}
	return 0
}

func (m *rowMount) totalShown(t *rx.Track) int {
	if m.limit.Groups == nil {
		return len(m.limit.shown(t, "", m.rows(t)))
	}
	return m.plan.Get(t).total
}

// sameRowEntries reports that two mounted entry slices hold the exact same snapshot revision and row
// ids, so stepping progressive mounting forward does not wake already-complete groups.
func sameRowEntries(a, b []rowEntry) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	if a[0].rev == 0 || a[0].rev != b[0].rev {
		return false
	}
	for i := range a {
		if a[i].rev != b[i].rev || a[i].row.ID != b[i].row.ID {
			return false
		}
	}
	return true
}

// memoEntries keeps the entries of a list for its rows, their ids and the places of the focus. A list
// whose revision changed counts as changed: its rows are compared one by one afterwards.
func memoEntries(ctx context.Context, entries rx.Getter[[]rowEntry]) *rx.Memo[[]rowEntry] {
	return rx.NewMemoEqual(ctx, sameRowEntries, entries)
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
	if m.rowPx.Peek() == 0 {
		rx.AfterCommit(m.ctx, m.measure)
	}
}

func (m *rowMount) setNear(near bool) {
	m.nearMu.Lock()
	wasNear := m.nearCount > 0
	if near {
		m.nearCount++
	} else if m.nearCount > 0 {
		m.nearCount--
	}
	nowNear := m.nearCount > 0
	m.nearMu.Unlock()
	if !wasNear && nowNear && m.pace.delay > 0 && !m.all.Peek() && m.ctx.Err() == nil {
		m.stop()
		m.schedule()
	}
}

func (m *rowMount) schedule() {
	m.nearMu.Lock()
	near := m.nearCount > 0
	idle := m.idleMode
	m.nearMu.Unlock()
	switch {
	case near:
		m.pacer.after(m.ctx, m.pace.delay, m.step)
	case idle:
		m.pacer.after(m.ctx, max(m.pace.delay, 16*time.Millisecond), m.step)
	case m.pace.idleDelay > 0:
		m.pacer.after(m.ctx, m.pace.idleDelay, func() {
			m.nearMu.Lock()
			m.idleMode = true
			m.nearMu.Unlock()
			m.step()
		})
	default:
		m.pacer.after(m.ctx, m.pace.delay, m.step)
	}
}

func (m *rowMount) stop() { m.pacer.stop() }

// listeners expands progressive rows immediately before printing, browser Ctrl+F / Cmd+F,
// hash links, or when keyboard focus reaches the last mounted row so Tab walks through every row.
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
		h.Delegate("focusin", "[data-row]", func(e h.Event) {
			if !m.capped(rx.Untracked()) || m.limit.list == nil {
				return
			}
			rowID := e.MatchedEl().Data("row")
			if rowID == "" {
				return
			}
			mounted := m.limit.list.FindAll("[data-row]")
			if n := len(mounted); n > 0 && (mounted[n-1].Data("row") == rowID || (n > 1 && mounted[n-2].Data("row") == rowID)) {
				m.step()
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
	plan := m.plan.Get(t)
	idx, ok := plan.byID[groupID]
	if !ok {
		return 0
	}
	span := plan.list[idx]
	shown := len(span.rows)
	if shown == 0 {
		return 0
	}
	mounted := min(shown, max(0, m.budget.Get(t)-span.offset))
	return max(0, shown-mounted)
}

func (m *rowMount) calcFirstPending(t *rx.Track) string {
	if !m.capped(t) {
		return ""
	}
	budget := max(0, m.budget.Get(t))
	for _, span := range m.plan.Get(t).list {
		if span.folded || len(span.rows) == 0 {
			continue
		}
		if span.offset+len(span.rows) > budget {
			return span.id
		}
	}
	return ""
}

// groupPendingSpacer reserves height for unmounted rows in one group and attaches NearWindow only
// to the first pending group in document order so lower off-screen groups do not each create an
// IntersectionObserver.
func (m *rowMount) groupPendingSpacer(o RowsOpts, groupID string) h.Node {
	return m.pendingSpacerWith(o,
		func(t *rx.Track) int { return m.groupPending(t, groupID) },
		func(t *rx.Track) bool { return m.firstPending != nil && m.firstPending.Get(t) == groupID })
}

// pendingSpacer reserves approximate vertical height for rows not yet mounted so scrollHeight
// and content below the list do not jump as progressive mounting steps forward.
func (m *rowMount) pendingSpacer(o RowsOpts, pending rx.Getter[int]) h.Node {
	return m.pendingSpacerWith(o, pending, rx.Const(true))
}

func (m *rowMount) isBrief(t *rx.Track) bool {
	if m.limit.Groups == nil {
		rows := m.rows(t)
		return len(rows) > 0 && rows[0].Brief
	}
	for _, span := range m.plan.Get(t).list {
		if len(span.rows) > 0 {
			return span.rows[0].Brief
		}
	}
	return false
}

func (m *rowMount) pendingSpacerWith(o RowsOpts, pending rx.Getter[int], shouldWatch rx.Getter[bool]) h.Node {
	if m.pace.initial <= 0 {
		return h.Fragment()
	}
	narrowUnit := 6.75
	if o.Plain {
		narrowUnit = 2.75
	} else if o.Abreast {
		narrowUnit = 5.5
	}
	return h.If(func(t *rx.Track) bool { return pending(t) > 0 }, func(context.Context) h.Node {
		watchNear := h.Group()
		if m.pace.delay > 0 {
			watchNear = h.OnMount(func(ctx context.Context, el *h.ElRef) {
				started := false
				active := false
				rx.OnCleanup(ctx, func() {
					if active {
						active = false
						m.setNear(false)
					}
				})
				rx.WatchSync(ctx, func(t *rx.Track) {
					if started || !shouldWatch(t) {
						return
					}
					started = true
					stopgap.AfterFirstPaint(ctx, func() {
						if ctx.Err() != nil || m.all.Peek() {
							return
						}
						seen := stopgap.NearWindow(ctx, el, rowNearWindow)
						rx.WatchSync(ctx, func(t *rx.Track) {
							now := seen(t)
							if now != active {
								active = now
								m.setNear(now)
							}
						})
					})
				})
			})
		}
		return h.Div(rowRoomStyle.Sheet(), h.Data("row-room", ""), h.Aria("hidden", "true"), watchNear,
			css.BindProp("--row-room", func(t *rx.Track) string {
				n := float64(max(0, pending(t)))
				if px := m.rowPx.Get(t); px > 0 {
					return fmt.Sprintf("%.1fpx", n*px)
				}
				unit := 4.0
				if o.Abreast || o.Plain || m.isBrief(t) {
					unit = 2.75
				}
				return fmt.Sprintf("%.2frem", n*unit)
			}),
			css.BindProp("--row-room-narrow", func(t *rx.Track) string {
				n := float64(max(0, pending(t)))
				if px := m.rowPx.Get(t); px > 0 {
					return fmt.Sprintf("%.1fpx", n*px)
				}
				return fmt.Sprintf("%.2frem", n*narrowUnit)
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
