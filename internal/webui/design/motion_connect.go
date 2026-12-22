// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// manyRows is where a list stops gliding: nobody can follow so many rows, and measuring them all
// takes longer than a frame.
const manyRows = 60

// Glide lets the children of a list go to their new places when their order changes. It is an item
// of the list itself. order are the ids of the children, from first to last: what they have as id or
// as data-row.
func Glide(ctx context.Context, order rx.Getter[[]string]) h.Item {
	list := &h.ElRef{}
	v := visitOf(ctx)
	last := slices.Clone(order(rx.Untracked()))
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := slices.Clone(order(t))
		same := slices.Equal(last, now)
		last = now
		if same || len(now) > manyRows || !v.moves(list) {
			return
		}
		before := placesOf(list, now)
		rx.AfterCommit(ctx, func() {
			for id, place := range placesOf(list, now) {
				if was, known := before[id]; known && (was.Left != place.Left || was.Top != place.Top) {
					newMover(ctx, child(list, id)).play(movement{time: changeTime, ease: easeOut, frames: []graphics.Keyframe{
						{"translate": px(was.Left-place.Left) + " " + px(was.Top-place.Top)}, {"translate": "0 0"},
					}}, nil)
				}
			}
		})
	})
	return h.Ref(list)
}

func child(list *h.ElRef, id string) *h.ElRef {
	return list.Find(`:scope > :is([id="` + id + `"], [data-row="` + id + `"])`)
}

// placesOf measures those children of a list that are there.
func placesOf(list *h.ElRef, ids []string) map[string]h.Rect {
	out := map[string]h.Rect{}
	for _, id := range ids {
		if el := child(list, id); el != nil {
			out[id] = el.BoundingRect()
		}
	}
	return out
}

var turnStyle = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("min-width: 0; perspective: 80rem")) }}

// Turning is a sheet with something on its back: a tile with its settings. Only one side is there
// at a time, also for a screen reader. turned says which.
func Turning(ctx context.Context, turned rx.Getter[bool], front, back func(context.Context) h.Node) h.Node {
	sheet := &h.ElRef{}
	shown := rx.New(turned(rx.Untracked()))
	v := visitOf(ctx)
	rx.WatchSync(ctx, func(t *rx.Track) {
		to := turned(t)
		if to == shown.Peek() {
			return
		}
		if !v.moves(sheet) {
			shown.Set(to)
			return
		}
		half, away := dropTime/2, "90deg"
		if !to {
			away = "-90deg"
		}
		edge := map[string]string{"90deg": "-90deg", "-90deg": "90deg"}[away]
		turn := newMover(ctx, sheet)
		// The other side takes over while the sheet stands on its edge.
		turn.play(movement{time: half, ease: easeIn, frames: []graphics.Keyframe{{"rotate": "y 0deg"}, {"rotate": "y " + away}}}, func() {
			shown.Set(to)
			turn.play(movement{time: half, ease: easeOut, frames: []graphics.Keyframe{{"rotate": "y " + edge}, {"rotate": "y 0deg"}}}, nil)
		})
	})
	return h.Div(turnStyle.Sheet(), h.Div(h.Ref(sheet), h.IfElse(shown.Get, back, front)))
}

var (
	markedStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.AttrSel(`[data-sliding="true"]`, css.Decls("--fw-bar-accent: transparent")))
	}}
	slidingStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 0; inset-inline-start: 0; width: var(--fw-border-width-accent); height: 1px; transform-origin: 0 0; background: var(--fw-blue); opacity: 0; pointer-events: none"))
	}}
)

// SlidingMark lets the mark at the current entry of a menu slide to the next one. It is an item of
// the menu, whose entries say aria-current. where is the address.
func SlidingMark(ctx context.Context, where rx.Getter[string]) h.Item {
	menu, mark := &h.ElRef{}, &h.ElRef{}
	m, ok := rx.Use(ctx, motionsKey)
	if !ok {
		return h.Group()
	}
	place := func() (frame graphics.Keyframe, found bool) {
		entry := menu.Find(`[aria-current="page"]`)
		if entry == nil {
			return nil, false
		}
		from, to := mark.BoundingRect(), entry.BoundingRect()
		return graphics.Keyframe{"translate": px(to.Left-from.Left) + " " + px(to.Top-from.Top), "scale": "1 " + strconv.FormatFloat(to.Height, 'f', 1, 64), "opacity": "1"}, to.Height > 0
	}
	last := where(rx.Untracked())
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := where(t)
		if now == last || !m.moves(menu) {
			last = now
			return
		}
		last = now
		before, had := place()
		if !had {
			return
		}
		menu.SetData("sliding", "true")
		rx.After(ctx, 0, func() {
			after, found := place()
			done := func() { menu.SetData("sliding", "false") }
			if !found {
				done()
				return
			}
			newMover(ctx, mark).play(movement{time: changeTime, ease: easeOut, frames: []graphics.Keyframe{before, after}}, done)
		})
	})
	return h.Group(markedStyle.Sheet(), h.Ref(menu), h.Span(slidingStyle.Sheet(), h.Ref(mark), h.Aria("hidden", "true")))
}

var pencilStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("position: absolute; inset-inline: 0; inset-block-end: 0; height: var(--fw-border-width-accent); transform-origin: 0 50%; background: var(--fw-blue); opacity: 0; pointer-events: none"))
}}

// pencilled marks a record in pencil for a moment when it was saved. It stands inside the record,
// which has to be positioned. saved gets what was saved last, from MarkSaved.
func (m *motions) pencilled(ctx context.Context, id string) h.Node {
	line := &h.ElRef{}
	rx.WatchSync(ctx, func(t *rx.Track) {
		if !m.saved.Get(t).has(id) {
			return
		}
		// A record that was just added is only now being drawn.
		rx.AfterCommit(ctx, func() {
			if m.moves(line) {
				newMover(ctx, line).play(movement{time: changeTime + time.Second, ease: easeOut, frames: []graphics.Keyframe{
					{"scale": "0 1", "opacity": "1"}, {"scale": "1 1", "opacity": "1"}, {"scale": "1 1", "opacity": "1"}, {"scale": "1 1", "opacity": "0"},
				}}, nil)
			}
		})
	})
	return h.Span(pencilStyle.Sheet(), h.Ref(line), h.Aria("hidden", "true"))
}

// saving is what was just saved. count tells two savings of one record apart.
type saving struct {
	ids   string // each between two line ends
	count int
}

func (s saving) has(id string) bool { return strings.Contains(s.ids, "\n"+id+"\n") }

// justSaved is how long a saving is news. A record that appears later is not marked.
const justSaved = 3 * time.Second

// Pencilled draws the mark for the record with this id.
func Pencilled(ctx context.Context, id string) h.Node {
	if m, ok := rx.Use(ctx, motionsKey); ok {
		return m.pencilled(ctx, id)
	}
	return h.Fragment()
}

// MarkSaved marks the records with these ids wherever they are on the page. Command does it for what
// it saved, so a page needs it only for a change that goes another way.
func MarkSaved(ctx context.Context, ids ...string) {
	m, ok := rx.Use(ctx, motionsKey)
	if !ok || len(ids) == 0 || len(ids) > manyRows {
		return
	}
	now := saving{ids: "\n" + strings.Join(ids, "\n") + "\n", count: m.saved.Peek().count + 1}
	m.saved.Set(now)
	rx.After(ctx, justSaved, func() {
		if m.saved.Peek() == now {
			m.saved.Set(saving{count: now.count})
		}
	})
}
