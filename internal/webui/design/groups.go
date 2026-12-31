// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"reflect"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Group is a part of a list under a heading of its own, such as the late to-dos or the accounts
// that hold cash.
type Group struct {
	ID    string
	Title string
	// Note is a quiet line under the title.
	Note string
	// Count is shown after the title when it is not 0.
	Count int
	// Total is the sum of the group. Nil shows none, for example when an exchange rate is missing.
	Total *kernel.Total
	// Tone and Signed format Total with the same visual contract as Row (Good/Bad/Plain, +/- sign).
	Tone   Tone
	Signed bool
	Rows   []Row
	// Folded hides the rows, when RowsOpts.OnFold lets people fold.
	Folded bool
	// Fixed is for a group that always shows its rows in a list whose rows fold. Its heading has no arrow.
	Fixed bool
	// Action is for all rows of the group, such as "Move all to today". ActionLabel optionally
	// gives it a group-specific aria-label.
	Action      *widgets.Action
	ActionLabel kit.Text
	// More adds rows at the end, such as "Show 20 more".
	More *widgets.Action
}

func groupItems(limit *rowLimit) h.Node {
	o := limit.RowsOpts
	return h.ForSlice(limit.mount.reachedGroups, func(g Group) string { return g.ID }, func(a, b Group) bool { return reflect.DeepEqual(a, b) },
		func(ctx context.Context, group rx.Read[Group], index rx.Read[int]) h.Node {
			id := a11y.UseID(ctx, "group")
			groupID := group.Peek().ID
			open := func(t *rx.Track) bool { return !folded(o, group.Get(t)) }
			first := func(t *rx.Track) string { return strconv.FormatBool(index.Get(t) == 0) }
			buildRows := func(ctx context.Context) h.Node {
				rows := func(t *rx.Track) []Row { return group.Get(t).Rows }
				entries := memoEntries(ctx, func(t *rx.Track) []rowEntry { return limit.mount.groupEntries(t, groupID) }).Get
				full := func(t *rx.Track) int { return limit.mount.groupFull(t, groupID) }
				var moreBtn h.Node
				if o.Limit > 0 {
					moreBtn = limit.button(groupID, rows)
				} else {
					moreBtn = h.Fragment()
				}
				return h.Fragment(
					h.If(func(t *rx.Track) bool { return len(entries(t)) > 0 }, func(ctx context.Context) h.Node {
						return h.Ul(rowsStyle.Sheet(), h.Data("row-list", ""), Glide(ctx, entryIDs(entries)), h.Aria("labelledby", id), rowItems(ctx, o, entries, full))
					}),
					limit.mount.groupPendingSpacer(o, groupID),
					moreBtn,
					optionalAction(func(t *rx.Track) *widgets.Action { return group.Get(t).More }, nil, groupMoreStyle.Sheet()))
			}
			var body h.Node
			if o.OnFold == nil {
				body = buildRows(ctx)
			} else {
				body = h.If(open, buildRows)
			}
			return h.Section(groupStyle.Sheet(), h.Data("group", groupID), h.BindAttr("data-first", first), h.Aria("labelledby", strings.TrimSpace(o.titleID+" "+id)),
				groupHead(ctx, o, group, id),
				h.Div(h.ID(id+"-rows"), groupRowsStyle.Sheet(), body))
		})
}

// folded reports that a group shows only its heading. Without OnFold nobody could open it again.
func folded(o RowsOpts, g Group) bool { return g.Folded && !g.Fixed && o.OnFold != nil }

func groupHead(ctx context.Context, o RowsOpts, group rx.Read[Group], id string) h.Node {
	name := h.Text(func(t *rx.Track) string { return group.Get(t).Title })
	count := h.If(func(t *rx.Track) bool { return group.Get(t).Count != 0 }, func(context.Context) h.Node {
		return h.Fragment(h.T(" "), h.Span(groupCountStyle.Sheet(), h.Text(func(t *rx.Track) string { return CountText(group.Get(t).Count) })))
	})
	control := []h.Item{h.Data(controlKey, headControl), h.Data(walkKey, id)}
	heading := []h.Item{groupTitle.Sheet()}
	if o.OnFold == nil || group.Peek().Fixed {
		// It can take the focus when the last row goes away.
		heading = append(heading, h.ID(id), h.TabIndex(-1), h.Data(controlKey, headControl), name, count)
	} else {
		heading = append(heading, foldButton(o, group, id, append(control, h.Span(foldLabel.Sheet(),
			h.Span(chevronStyle.Sheet(), h.Aria("hidden", "true"), IconChevron.Draw(ctx)), h.Span(foldWords.Sheet(), h.ID(id), name, count)))))
	}
	alone := func(t *rx.Track) string {
		return strconv.FormatBool(folded(o, group.Get(t)) || len(group.Get(t).Rows) == 0)
	}
	box := h.Fragment()
	if o.Selection != nil {
		box = o.Selection.groupBox(ctx, o, group)
	}
	// Beside the title of a narrow list there is room for a sum or for a button, not for both. In a
	// wide one the button stands between them, so that the sum keeps the column of the figures.
	beside := h.BindAttr("data-beside", func(t *rx.Track) string { return strconv.FormatBool(group.Get(t).Total == nil) })
	return h.Div(groupHeadStyle.Sheet(), h.BindAttr("data-alone", alone), box,
		h.Div(groupTopStyle.Sheet(), beside, groupLevel(o)(heading...),
			optionalAction(func(t *rx.Track) *widgets.Action { return group.Get(t).Action }, func(t *rx.Track) kit.Text { return group.Get(t).ActionLabel }, h.Group(groupActionStyle.Sheet(), beside))),
		headTotal(o, func(t *rx.Track) *kernel.Total { return group.Get(t).Total },
			func(t *rx.Track) string { return group.Get(t).Note },
			func(t *rx.Track) Tone { return group.Get(t).Tone },
			func(t *rx.Track) bool { return group.Get(t).Signed }))
}

// groupLevel keeps the headings of a page without gaps.
func groupLevel(o RowsOpts) func(...h.Item) h.Node {
	switch {
	case o.Plain && !o.Title.Zero():
		return h.H4
	case o.Plain || !o.Title.Zero():
		return h.H3
	}
	return h.H2
}

func foldButton(o RowsOpts, group rx.Read[Group], id string, items []h.Item) h.Node {
	fold := func(want bool) {
		if g := group.Peek(); g.Folded != want {
			o.OnFold(g.ID, want)
		}
	}
	return h.Button(append(items, foldButtonLook.Sheet(), h.ID(id+"-fold"), h.Type("button"), h.Aria("controls", id+"-rows"),
		h.BindAttr("aria-expanded", func(t *rx.Track) string { return strconv.FormatBool(!group.Get(t).Folded) }),
		h.OnClick(func(h.Event) { fold(!group.Peek().Folded) }),
		arrowKeys(func() bool { return group.Peek().Folded }, fold))...)
}

// optionalAction is a button that is there only while the data has one. It is drawn again when it
// becomes a different one.
func optionalAction(action rx.Getter[*widgets.Action], label rx.Getter[kit.Text], look h.Item) h.Node {
	return h.Key(func(t *rx.Track) string {
		if action(t) == nil {
			return ""
		}
		return actionShape(*action(t))
	}, func(ctx context.Context, shape string) h.Node {
		if shape == "" {
			return h.Fragment()
		}
		first := *action(rx.Untracked())
		o := actionOpts(ctx, first, func(t *rx.Track) widgets.Action { return newest(action(t)) })
		if label != nil && !label(rx.Untracked()).Zero() {
			o.AriaLabel = kit.Fn(func(t *rx.Track) string {
				if l := label(t); !l.Zero() {
					return l.Getter(ctx)(t)
				}
				return newest(action(t)).Label.Getter(ctx)(t)
			})
		}
		return h.Div(look, bare(first), Button(ctx, o))
	})
}
