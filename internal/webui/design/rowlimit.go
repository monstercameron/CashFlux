// SPDX-License-Identifier: MIT

package design

import (
	"cmp"
	"context"
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// rowLimit shortens the rows of a list and says how many it leaves out, so that no page can forget
// to. Each group has a limit of its own.
type rowLimit struct {
	RowsOpts
	// whole are the groups that people opened. A list without groups has the id "".
	whole *rx.Signal[map[string]bool]
	list  *h.ElRef
	mount *rowMount
}

func newRowLimit(ctx context.Context, o RowsOpts) *rowLimit {
	l := &rowLimit{RowsOpts: o, whole: rx.NewEqual(map[string]bool{}, maps.Equal[map[string]bool]), list: &h.ElRef{}}
	l.mount = newRowMount(ctx, l)
	return l
}

// left is how many rows are out of sight at first. A single one is not worth a button: it has the
// height of a row itself.
func (l *rowLimit) left(rows []Row) int {
	if l.Limit <= 0 || len(rows) <= l.Limit+1 {
		return 0
	}
	return len(rows) - l.Limit
}

// shown are the rows in sight. While people select they see all of them, or they would choose
// records they do not know about.
func (l *rowLimit) shown(t *rx.Track, group string, rows []Row) []Row {
	left := l.left(rows)
	if left == 0 || l.whole.Get(t)[group] || l.Selection != nil && l.Selection.active(t) {
		return rows
	}
	return rows[:len(rows)-left]
}

// button opens the rest of the rows, and shortens the list again.
func (l *rowLimit) button(group string, rows rx.Getter[[]Row]) h.Node {
	return h.If(func(t *rx.Track) bool {
		return l.left(rows(t)) > 0 && (l.Selection == nil || !l.Selection.active(t))
	}, func(ctx context.Context) h.Node {
		return h.Div(rowsMoreStyle.Sheet(), Button(ctx, kit.ButtonOpts{
			Common:  kit.Common{Size: kit.SizeSm, Attrs: []h.Item{moreButtonStyle.Sheet(), h.Data(controlKey, "more")}},
			Variant: kit.Ghost, Label: kit.Fn(func(t *rx.Track) string { return l.label(ctx, t, group, rows(t)) }),
			OnClick: func() { l.turn(ctx, group, rows(rx.Untracked())) },
		}))
	})
}

func (l *rowLimit) label(ctx context.Context, t *rx.Track, group string, rows []Row) string {
	i18n.Locale(ctx)(t)
	if l.whole.Get(t)[group] {
		return i18n.T(ctx, "web.rows.fewer")
	}
	left, text := l.left(rows), ""
	if l.MoreText != nil {
		text = l.MoreText(group, left)
	}
	return cmp.Or(text, i18n.Plural(ctx, "web.rows.more", float64(left)))
}

// turn opens or shortens a list. The focus goes on at the first row that is new, where reading goes
// on as well. A title that is no link cannot take it, and then it stays on the button.
func (l *rowLimit) turn(ctx context.Context, group string, rows []Row) {
	now := maps.Clone(l.whole.Peek())
	now[group] = !now[group]
	l.whole.Set(now)
	left := l.left(rows)
	if !now[group] || left == 0 {
		return
	}
	l.mount.expandAll()
	next := rows[len(rows)-left].ID
	rx.AfterCommit(ctx, func() {
		for _, title := range l.list.FindAll("[data-" + walkKey + "]") {
			if at := placeOf(title); at.row == next && at.group == group {
				title.Focus()
				return
			}
		}
	})
}
