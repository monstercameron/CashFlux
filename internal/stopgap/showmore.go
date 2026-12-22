// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// ShowMoreOpts parameterises ShowMore.
type ShowMoreOpts[T any] struct {
	kit.Common
	Label  kit.Text // names the list
	Items  rx.Getter[[]T]
	Key    func(T) string
	Equal  func(a, b T) bool // skips redrawing an unchanged row; nil always redraws
	Render func(ctx context.Context, item rx.Read[T]) h.Node
	Limit  int // items shown while closed; 0 shows every item
	// MoreLabel names the button for the number of hidden items, such as
	// "Show 3 more". LessLabel is its text while the list is open.
	MoreLabel func(hidden int) string
	LessLabel kit.Text
	Open      *rx.Signal[bool] // nil keeps the state inside
}

var showMoreList = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: flex; flex-direction: column; gap: var(--fw-space-xs); margin: 0; padding: 0; list-style: none; min-width: 0"))
}}

// ShowMore lists the first few items and a button that shows the rest in place.
// The button is left out when nothing is hidden.
//
// Stands in for monstercameron/GoWebFrameWidgets#182.
func ShowMore[T any](ctx context.Context, o ShowMoreOpts[T]) h.Node {
	open := o.Open
	if open == nil {
		open = rx.New(false)
	}
	items := func(t *rx.Track) []T {
		if o.Items == nil {
			return nil
		}
		return o.Items(t)
	}
	hidden := func(t *rx.Track) int { return hiddenCount(len(items(t)), o.Limit) }
	shown := func(t *rx.Track) []T {
		list := items(t)
		if open.Get(t) {
			return list
		}
		return list[:len(list)-hiddenCount(len(list), o.Limit)]
	}
	same := o.Equal
	if same == nil {
		same = func(T, T) bool { return false }
	}
	id := o.ElementID(ctx, "showmore")
	list := []h.Item{showMoreList.Sheet(), h.ID(id), h.ForSlice(shown, o.Key, same, func(ctx context.Context, item rx.Read[T], _ rx.Read[int]) h.Node {
		return h.Li(o.Render(ctx, item))
	})}
	if !o.Label.Zero() {
		list = append(list, o.Label.Attr(ctx, "aria-label"))
	}
	list = append(list, o.Attrs...)
	less := o.LessLabel.Getter(ctx)
	return h.Div(ds.ColTight, h.Ul(list...), h.If(func(t *rx.Track) bool { return hidden(t) > 0 }, func(ctx context.Context) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: id + "-toggle", Size: kit.SizeSm, Attrs: []h.Item{h.Aria("controls", id), h.BindAttr("aria-expanded", func(t *rx.Track) string {
				if open.Get(t) {
					return "true"
				}
				return "false"
			})}},
			Variant: kit.Ghost,
			Label: kit.Fn(func(t *rx.Track) string {
				if open.Get(t) || o.MoreLabel == nil {
					return less(t)
				}
				return o.MoreLabel(hidden(t))
			}),
			OnClick: func() { open.Set(!open.Peek()) },
		})
	}))
}

// hiddenCount is how many of total items a closed list leaves out.
func hiddenCount(total, limit int) int {
	if limit <= 0 {
		return 0
	}
	return max(0, total-limit)
}
