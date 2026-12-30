// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// This file keeps the room of the rows that a rowMount has not mounted yet.

// rowNearWindow is how close a pending row spacer must come to the viewport before more rows
// mount immediately. One above the window always is: only the first list with waiting rows is watched, and
// somebody who scrolled past it looks at the empty room of the ones below.
const rowNearWindow = "1000000px 0px 200px"

var rowRoomStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(
		css.Decls("height: var(--row-room); pointer-events: none"),
		css.Container("(max-width: 36.99rem)", css.Decls("height: var(--row-room-narrow, var(--row-room))")),
	)
}}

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
		func(t *rx.Track) int { return m.groupPending(t, groupID) }, rx.Const(0),
		func(t *rx.Track) bool { return m.firstPending != nil && m.firstPending.Get(t) == groupID })
}

// pendingSpacer reserves approximate vertical height for rows not yet mounted so scrollHeight
// and content below the list do not jump as progressive mounting steps forward.
func (m *rowMount) pendingSpacer(o RowsOpts, pending rx.Getter[int]) h.Node {
	return m.pendingSpacerWith(o, pending, rx.Const(0), rx.Const(true))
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

// pendingSpacerWith keeps the room of pending rows and of the headings of as many groups.
func (m *rowMount) pendingSpacerWith(o RowsOpts, pending, heads rx.Getter[int], shouldWatch rx.Getter[bool]) h.Node {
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
				unit := 4.0
				if o.Abreast || o.Plain || m.isBrief(t) {
					unit = 2.75
				}
				return m.room(t, pending(t), heads(t), unit)
			}),
			css.BindProp("--row-room-narrow", func(t *rx.Track) string { return m.room(t, pending(t), heads(t), narrowUnit) }))
	})
}

// room is the height of rows and headings, as measured or, before that, as so many rem for a row.
func (m *rowMount) room(t *rx.Track, rows, heads int, rem float64) string {
	n, groups := float64(max(0, rows)), float64(max(0, heads))
	if row := m.rowPx.Get(t); row > 0 {
		return fmt.Sprintf("%.1fpx", n*row+groups*m.headPx.Get(t))
	}
	return fmt.Sprintf("%.2frem", n*rem+groups*headRem)
}
