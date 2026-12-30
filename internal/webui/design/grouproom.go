// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// This file keeps the room of the groups that a rowMount has not reached yet. On a phone a page of
// payments has a heading for every day, most of them far below the window, and drawing them takes a tenth
// of the time until the page is ready. They come together with their first row. A wide list has all its
// headings at once, because their sums decide how wide its columns are, and so has a list that folds,
// because its headings are what people compare.

// headRem is about how high the heading of a group is, before one was measured.
const headRem = 2.6

// watchGroups decides how many groups are drawn.
func (m *rowMount) watchGroups(ctx context.Context) {
	narrow := rx.Const(false)
	if m.limit.OnFold == nil && m.pace.initial > 0 {
		narrow = observers.MatchMedia(ctx, ds.BelowMD)
	}
	m.reached = rx.NewMemo(ctx, func(t *rx.Track) int {
		plan := m.plan.Get(t)
		if !narrow(t) || !m.capped(t) {
			return len(plan.list)
		}
		budget := m.budget.Get(t)
		for i, g := range plan.list {
			if i > 0 && len(g.rows) > 0 && g.offset >= budget {
				return i
			}
		}
		return len(plan.list)
	})
}

// reachedGroups are the groups that are drawn.
func (m *rowMount) reachedGroups(t *rx.Track) []Group {
	groups := m.groups(t)
	return groups[:min(m.reached.Get(t), len(groups))]
}

// groupsAhead are the groups that are not drawn yet, and rowsAhead the rows in them.
func (m *rowMount) groupsAhead(t *rx.Track) int { return len(m.plan.Get(t).list) - m.reached.Get(t) }

func (m *rowMount) rowsAhead(t *rx.Track) int {
	plan, reached := m.plan.Get(t), m.reached.Get(t)
	if reached >= len(plan.list) {
		return 0
	}
	return plan.total - plan.list[reached].offset
}

// groupsSpacer keeps the room of the groups that are not drawn yet, below those that are.
func (m *rowMount) groupsSpacer(o RowsOpts) h.Node {
	return m.pendingSpacerWith(o, m.rowsAhead, m.groupsAhead, func(t *rx.Track) bool {
		at, waits := m.plan.Get(t).byID[m.firstPending.Get(t)]
		return waits && at >= m.reached.Get(t)
	})
}

// measureHead returns how high the heading of the first group of a list is, or 0.
func measureHead(list *h.ElRef) float64 {
	if list == nil || !list.IsConnected() {
		return 0
	}
	groups, bodies := list.FindAll("[data-group]"), list.FindAll("[data-group] > :last-child")
	if len(groups) == 0 || len(bodies) == 0 {
		return 0
	}
	return max(0, groups[0].BoundingRect().Height-bodies[0].BoundingRect().Height)
}
