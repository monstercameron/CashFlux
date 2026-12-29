// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/money"
)

// HeldPart is one account in a bar of HeldPicture.
type HeldPart struct {
	ID, Name string
	// Amount is above zero, and in the same currency as all others.
	Amount money.Money
	// Note is what else to say about it: "72% of what you own".
	Note string
	// Doubt draws it striped, because its amount may be wrong.
	Doubt bool
}

// HeldSide is one bar: "You own $371,129.18" and what that is made of, the largest part first.
type HeldSide struct {
	Says  string
	Parts []HeldPart
}

// HeldOpts parameterises HeldPicture. A side without parts has no bar.
type HeldOpts struct {
	Owned, Owed rx.Getter[HeldSide]
}

// HeldPicture lays what people own and what they owe next to each other as two bars of one scale,
// each taken apart into its accounts. Pressing a part chooses its account. At rest it reads out the
// largest part of the first bar, which the title of the Showpiece speaks of.
func HeldPicture(o HeldOpts) Picture {
	return Picture{parts: o.parts, rest: o.resting, draw: o.draw}
}

// heldPlace is a part with its place on the bar. Both are shares of the longer bar.
type heldPlace struct {
	HeldPart
	start, size float64
	step        string // how much ink it has
	// room is what its name can take: up to the next name, or to the end of the picture.
	room float64
}

// heldSteps keep neighbours apart in one colour.
var heldSteps = []string{"100%", "68%", "44%", "84%", "56%", "34%"}

func (o HeldOpts) sides(t *rx.Track) []HeldSide {
	return slices.DeleteFunc([]HeldSide{o.Owned(t), o.Owed(t)}, func(side HeldSide) bool { return len(side.Parts) == 0 })
}

func (o HeldOpts) parts(t *rx.Track) []PicturePart {
	var out []PicturePart
	for _, side := range o.sides(t) {
		for _, part := range side.Parts {
			out = append(out, PicturePart{ID: part.ID, Name: part.Name, Value: FullAmount(part.Amount), Note: part.Note})
		}
	}
	return out
}

func (o HeldOpts) resting(t *rx.Track) string {
	if sides := o.sides(t); len(sides) > 0 {
		return sides[0].Parts[0].ID
	}
	return ""
}

func (s HeldSide) length() float64 {
	sum := 0.0
	for _, part := range s.Parts {
		sum += max(PlotValue(part.Amount), 0)
	}
	return sum
}

// heldLeast is how much of the longer bar a side takes at least. In true proportion a card of $200 beside a
// house would be thinner than a pixel, and nobody would see that something is owed.
const heldLeast = 0.01

// places lays the parts of a side one after another.
func (o HeldOpts) places(t *rx.Track, side rx.Getter[HeldSide]) []heldPlace {
	whole := max(o.Owned(t).length(), o.Owed(t).length())
	if whole <= 0 {
		return nil
	}
	if own := side(t).length(); own > 0 && own < heldLeast*whole {
		whole = own / heldLeast
	}
	parts := side(t).Parts
	out := make([]heldPlace, len(parts))
	at := 0.0
	for i, part := range parts {
		size := max(PlotValue(part.Amount), 0) / whole
		out[i] = heldPlace{HeldPart: part, start: at, size: size, step: heldSteps[i%len(heldSteps)]}
		at += size
	}
	return out
}

// named are the parts with room for a name.
func (o HeldOpts) named(t *rx.Track, side rx.Getter[HeldSide]) []heldPlace {
	out := slices.DeleteFunc(o.places(t, side), func(p heldPlace) bool { return p.size < namedFrom })
	end := 1.0
	for i := len(out) - 1; i >= 0; i-- {
		out[i].room = end - out[i].start
		end = out[i].start
	}
	return out
}

// partAt is the id of the part at a place of the drawing, both from 0 to 1. Beyond the end of the
// shorter bar it is its last part.
func (o HeldOpts) partAt(t *rx.Track, x, y float64) string {
	getters := slices.DeleteFunc([]rx.Getter[HeldSide]{o.Owned, o.Owed}, func(side rx.Getter[HeldSide]) bool { return len(side(t).Parts) == 0 })
	if len(getters) == 0 {
		return ""
	}
	places := o.places(t, getters[min(max(int(y*float64(len(getters))), 0), len(getters)-1)])
	for _, place := range places {
		if x < place.start+place.size {
			return place.ID
		}
	}
	return places[len(places)-1].ID
}

// namedFrom is the share of the longer bar from which a part has room for its name.
const namedFrom = 0.16

var (
	// All sides are equally high, so that partAt knows which one is pointed at.
	heldStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: grid; grid-template-columns: minmax(0, 1fr); grid-auto-rows: 1fr"))
	}}
	heldSide = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(inkRules(), css.Decls("display: grid; grid-template-rows: auto auto 1fr; gap: var(--fw-space-xs); min-width: 0; padding-block: var(--fw-space-xs)"))...)
	}}
	heldSays = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-weight: var(--fw-weight-semibold); font-variant-numeric: tabular-nums lining-nums; line-height: var(--fw-leading-tight); color: var(--fw-fg)"))
	}}
	heldTrack = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; height: 2.75rem; overflow: clip"), css.Container("(min-width: 44rem)", css.Decls("height: 4rem")))
	}}
	heldMoves = css.Media("(prefers-reduced-motion: no-preference)", css.Transition("translate var(--fw-duration-long) var(--fw-ease-out), scale var(--fw-duration-long) var(--fw-ease-out), opacity var(--fw-duration-fast) var(--fw-ease)"))
	heldInk   = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; transform-origin: 0 50%; translate: var(--start) 0; scale: var(--size) 1; background: color-mix(in srgb, var(--ink) var(--step), var(--fw-surface-elev))"),
			// The stripes lie along the bar, because scale would squeeze any others together.
			// Tile a single linear-gradient instead of repeating-linear-gradient: Firefox drops
			// repeating-linear-gradient on wide bars scaled horizontally via scale: var(--size) 1.
			css.AttrSel(`[data-doubt="true"]`, css.Decls("background: linear-gradient(0deg, color-mix(in srgb, var(--ink) var(--step), var(--fw-surface-elev)) 0 0.25rem, var(--fw-surface-elev) 0.25rem 0.4375rem) 0 0 / 100% 0.4375rem repeat-y")),
			css.AttrSel(`[data-on="false"]`, css.Decls("opacity: 0.45")), heldMoves)
	}}
	// The cut lies at the start of each part but the first. It is as long as the bar, because a
	// share in translate is one of the element's own width.
	heldCut = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; translate: var(--start) 0; border-inline-start: 0.125rem solid var(--fw-surface-elev)"), heldMoves)
	}}
	heldNames = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; min-height: 1.5em; font-size: var(--fw-text-sm); line-height: 1.5"))
	}}
	heldName = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 0; inset-inline-start: var(--start); max-width: var(--room); padding-inline-end: var(--fw-space-sm); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--fw-muted)"),
			css.AttrSel(`[data-on="true"]`, css.Decls("color: var(--fw-fg)")))
	}}
)

func (o HeldOpts) draw(ctx context.Context, s *stage) h.Node {
	bar := func(name string, ink Ink, side rx.Getter[HeldSide]) h.Node {
		return h.If(func(t *rx.Track) bool { return len(side(t).Parts) > 0 }, func(ctx context.Context) h.Node {
			return o.bar(ctx, s, name, ink, side)
		})
	}
	return h.Div(heldStyle.Sheet(), bar("owned", OwnedInk, o.Owned), bar("owed", OwedInk, o.Owed),
		s.readerBy(func(e h.Event, r h.Rect) string {
			return o.partAt(rx.Untracked(), e.OffsetX()/r.Width, e.OffsetY()/max(r.Height, 1))
		}))
}

// bar is one side: what it says, its parts, and the names of those that have room for one.
func (o HeldOpts) bar(ctx context.Context, s *stage, name string, ink Ink, side rx.Getter[HeldSide]) h.Node {
	places := func(t *rx.Track) []heldPlace { return o.places(t, side) }
	id := func(p heldPlace) string { return p.ID }
	same := func(a, b heldPlace) bool { return a == b }
	return h.Div(heldSide.Sheet(), h.Data("ink", strconv.Itoa(int(ink))), h.Data("side", name), h.Aria("hidden", "true"),
		h.Div(heldSays.Sheet(), h.Text(func(t *rx.Track) string { return side(t).Says })),
		opened(ctx, s.name+" "+name, h.Div(heldTrack.Sheet(), h.ForSlice(places, id, same, func(_ context.Context, item rx.Read[heldPlace], index rx.Read[int]) h.Node {
			start := css.BindProp("--start", func(t *rx.Track) string { return percent(item.Get(t).start) })
			return h.Fragment(
				h.Span(heldInk.Sheet(), h.Data("part", item.Peek().ID), s.lit(item.Peek().ID), start,
					h.BindAttr("data-doubt", func(t *rx.Track) string { return boolText(item.Get(t).Doubt) }),
					css.BindProp("--size", func(t *rx.Track) string { return percent(item.Get(t).size) }),
					css.BindProp("--step", func(t *rx.Track) string { return item.Get(t).step })),
				h.If(func(t *rx.Track) bool { return index.Get(t) > 0 }, func(context.Context) h.Node { return h.Span(heldCut.Sheet(), start) }))
		}))),
		h.Div(heldNames.Sheet(), h.ForSlice(func(t *rx.Track) []heldPlace { return o.named(t, side) }, id, same, func(_ context.Context, item rx.Read[heldPlace], _ rx.Read[int]) h.Node {
			return h.Span(heldName.Sheet(), s.lit(item.Peek().ID),
				css.BindProp("--start", func(t *rx.Track) string { return percent(item.Get(t).start) }),
				css.BindProp("--room", func(t *rx.Track) string { return percent(item.Get(t).room) }),
				h.Text(func(t *rx.Track) string { return item.Get(t).Name }))
		})))
}

// lit says whether a part is the one that is pointed at. While nobody points, none is marked.
func (s *stage) lit(id string) h.Item {
	return h.BindAttr("data-on", func(t *rx.Track) string {
		if now, pointed := s.active(t); pointed {
			return boolText(now.ID == id)
		}
		return ""
	})
}
