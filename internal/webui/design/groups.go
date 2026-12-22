// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"reflect"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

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
	Rows  []Row
	// Folded hides the rows, when RowsOpts.OnFold lets people fold.
	Folded bool
	// Action is for all rows of the group, such as "Move all to today".
	Action *widgets.Action
	// More adds rows at the end, such as "Show 20 more".
	More *widgets.Action
}

func groupItems(o RowsOpts) h.Node {
	return h.ForSlice(o.Groups, func(g Group) string { return g.ID }, func(a, b Group) bool { return reflect.DeepEqual(a, b) },
		func(ctx context.Context, group rx.Read[Group], index rx.Read[int]) h.Node {
			id := a11y.UseID(ctx, "group")
			open := func(t *rx.Track) bool { return !folded(o, group.Get(t)) }
			first := func(t *rx.Track) string { return strconv.FormatBool(index.Get(t) == 0) }
			return h.Section(groupStyle.Sheet(), h.Data("group", group.Peek().ID), h.BindAttr("data-first", first), h.Aria("labelledby", id),
				groupHead(ctx, o, group, id),
				h.Div(h.ID(id+"-rows"), groupRowsStyle.Sheet(), h.If(open, func(ctx context.Context) h.Node {
					return h.Fragment(
						h.Ul(rowsStyle.Sheet(), h.Aria("labelledby", id), rowItems(func(t *rx.Track) []Row { return group.Get(t).Rows })),
						optionalAction(func(t *rx.Track) *widgets.Action { return group.Get(t).More }, groupMoreStyle.Sheet()))
				})))
		})
}

// folded reports that a group shows only its heading. Without OnFold nobody could open it again.
func folded(o RowsOpts, g Group) bool { return g.Folded && o.OnFold != nil }

func groupHead(ctx context.Context, o RowsOpts, group rx.Read[Group], id string) h.Node {
	name := h.Text(func(t *rx.Track) string { return group.Get(t).Title })
	count := h.If(func(t *rx.Track) bool { return group.Get(t).Count != 0 }, func(context.Context) h.Node {
		return h.Fragment(h.T(" "), h.Span(groupCountStyle.Sheet(), h.Text(func(t *rx.Track) string { return strconv.Itoa(group.Get(t).Count) })))
	})
	control := []h.Item{h.Data(controlKey, headControl), h.Data(walkKey, id)}
	heading := []h.Item{groupTitle.Sheet()}
	if o.OnFold == nil {
		// It can take the focus when the last row goes away.
		heading = append(heading, h.ID(id), h.TabIndex(-1), h.Data(controlKey, headControl), name, count)
	} else {
		heading = append(heading, foldButton(o, group, id, append(control, h.Span(foldLabel.Sheet(),
			h.Span(chevronStyle.Sheet(), h.Aria("hidden", "true"), IconChevron.Draw(ctx)), h.Span(h.ID(id), name, count)))))
	}
	alone := func(t *rx.Track) string {
		return strconv.FormatBool(folded(o, group.Get(t)) || len(group.Get(t).Rows) == 0)
	}
	return h.Div(groupHeadStyle.Sheet(), h.BindAttr("data-alone", alone), groupLevel(o)(heading...),
		h.Key(func(t *rx.Track) string { return totalKey(group.Get(t).Total) }, func(ctx context.Context, _ string) h.Node {
			return headTotal(ctx, group.Peek().Total)
		}),
		h.If(func(t *rx.Track) bool { return group.Get(t).Note != "" }, func(context.Context) h.Node {
			return h.Span(factStyle.Sheet(), headNoteStyle.Sheet(), h.Text(func(t *rx.Track) string { return group.Get(t).Note }))
		}),
		// Beside the title there is room for a sum or for a button, not for both.
		optionalAction(func(t *rx.Track) *widgets.Action { return group.Get(t).Action }, h.Group(groupActionStyle.Sheet(),
			h.BindAttr("data-beside", func(t *rx.Track) string { return strconv.FormatBool(group.Get(t).Total == nil) }))))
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
		h.OnKeyDown(func(e h.Event) {
			switch e.Key() {
			case "ArrowLeft":
				fold(true)
			case "ArrowRight":
				fold(false)
			}
		}))...)
}

// optionalAction is a button that is there only while the data has one. It is drawn again when it
// becomes a different one.
func optionalAction(action rx.Getter[*widgets.Action], look h.Item) h.Node {
	return h.Key(func(t *rx.Track) string {
		if action(t) == nil {
			return ""
		}
		return actionShape(*action(t))
	}, func(ctx context.Context, shape string) h.Node {
		if shape == "" {
			return h.Fragment()
		}
		button := actionButton(ctx, *action(rx.Untracked()), func(t *rx.Track) widgets.Action { return newest(action(t)) })
		return h.Div(look, button)
	})
}
