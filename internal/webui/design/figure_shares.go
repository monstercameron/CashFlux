// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// SharePart is one part of a SharesPicture.
type SharePart struct {
	ID, Name string
	// Count is how many of the counted things it has. A part without any is left out.
	Count int
	// Value is the count in words, "212 transactions", and Note what else to say about it.
	Value, Note string
	// Rest draws it pale: what is left over, such as what nothing covers.
	Rest bool
	Tone Tone
}

// SharesPicture shows counted things as one bar and what it is made of, in the order of parts. At rest
// it reads out the first one. The names stand below the parts that have room for them, and on a phone
// in a list.
func SharesPicture(parts rx.Getter[[]SharePart]) Picture {
	p := sharesOf(parts)
	return Picture{parts: p.parts, rest: p.resting, draw: p.draw, columns: [3]kit.Text{1: kit.Msg("web.picture.count")}}
}

// sharesOf are the parts of the bar.
type sharesOf rx.Getter[[]SharePart]

// sharePlace is a part with its place on the bar, from 0 to 1.
type sharePlace struct {
	SharePart
	start, size float64
	step        string // how much ink it has
	// room is what its name can take: up to the next name, or to the end of the bar.
	room float64
}

func (p sharesOf) counted(t *rx.Track) []SharePart {
	return slices.DeleteFunc(slices.Clone(p(t)), func(part SharePart) bool { return part.Count <= 0 })
}

func (p sharesOf) parts(t *rx.Track) []PicturePart {
	places := p.places(t)
	out := make([]PicturePart, len(places))
	for i, place := range places {
		out[i] = PicturePart{ID: place.ID, Name: place.Name, Value: place.Value, Note: place.Note, Tone: place.Tone, at: place.start + place.size/2}
	}
	return out
}

func (p sharesOf) resting(t *rx.Track) string {
	if parts := p.counted(t); len(parts) > 0 {
		return parts[0].ID
	}
	return ""
}

// places lays the parts one after another.
func (p sharesOf) places(t *rx.Track) []sharePlace {
	parts := p.counted(t)
	all := 0
	for _, part := range parts {
		all += part.Count
	}
	out := make([]sharePlace, len(parts))
	before := 0
	for i, part := range parts {
		out[i] = sharePlace{SharePart: part, start: float64(before) / float64(all), size: float64(part.Count) / float64(all), step: heldSteps[i%len(heldSteps)]}
		before += part.Count
	}
	return out
}

// nameShare is about the share of the narrowest bar with names below it that one letter of a name takes.
const nameShare = 0.016

// named are the parts with room for a name: the large ones, whose name may be shortened, and those that
// are wider than their name.
func (p sharesOf) named(t *rx.Track) []sharePlace {
	out := slices.DeleteFunc(p.places(t), func(place sharePlace) bool {
		return place.size < namedFrom && place.size < nameShare*float64(len([]rune(place.Name))+1)
	})
	end := 1.0
	for i := len(out) - 1; i >= 0; i-- {
		out[i].room = end - out[i].start
		end = out[i].start
	}
	return out
}

// partAt is the id of the part at a place along the bar, from 0 to 1.
func (p sharesOf) partAt(t *rx.Track, x float64) string {
	places := p.places(t)
	for _, place := range places {
		if x < place.start+place.size {
			return place.ID
		}
	}
	return places[len(places)-1].ID
}

// shareInks are the colours of a part. What is left over is pale whatever it means.
func shareInks() []css.Rule {
	return []css.Rule{
		css.Decls("--ink: var(--fw-chart-1); --fill: color-mix(in srgb, var(--ink) var(--step), var(--fw-surface-elev))"),
		css.AttrSel(`[data-tone="good"]`, css.Decls("--ink: var(--fw-emerald)")),
		css.AttrSel(`[data-tone="watch"]`, css.Decls("--ink: var(--fw-chart-3)")),
		css.AttrSel(`[data-tone="bad"]`, css.Decls("--ink: var(--fw-signal)")),
		css.AttrSel(`[data-rest="true"]`, css.Decls("--fill: color-mix(in srgb, var(--fw-muted) 30%, var(--fw-surface-elev))")),
	}
}

var (
	sharesRead = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs); padding-block: var(--fw-space-xs)"))
	}}
	shareInk = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(shareInks(), css.Decls("position: absolute; inset: 0; transform-origin: 0 50%; translate: var(--start) 0; scale: var(--size) 1; background: var(--fill)"),
			css.AttrSel(`[data-on="false"]`, css.Decls("opacity: 0.45")), heldMoves)...)
	}}
	shareNames = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; min-height: 1.5em; font-size: var(--fw-text-sm); line-height: 1.5"), css.Container(slimPicture, css.Decls("display: none")))
	}}
	shareList = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: none; margin: 0; padding: 0; list-style: none"), css.Container(slimPicture, css.Decls("display: grid; gap: var(--fw-space-2xs)")))
	}}
	shareLine = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 var(--fw-space-sm); font-size: var(--fw-text-sm); line-height: 1.5; color: var(--fw-fg-soft)"),
			css.AttrSel(`[data-on="true"]`, css.Decls("color: var(--fw-fg); font-weight: var(--fw-weight-semibold)")))
	}}
	shareDot = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(shareInks(), css.Decls("flex: none; width: 0.75em; height: 0.75em; background: var(--fill)"))...)
	}}
	shareName  = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("flex: 1 1 8rem; min-width: 0; overflow-wrap: anywhere")) }}
	shareValue = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin-inline-start: auto; font-variant-numeric: tabular-nums lining-nums"))
	}}
)

// shareLook is how a part is coloured, on the bar and in the list.
func shareLook(item rx.Read[sharePlace]) h.Item {
	return h.Group(toneAttr(func(t *rx.Track) Tone { return item.Get(t).Tone }),
		h.BindAttr("data-rest", func(t *rx.Track) string { return boolText(item.Get(t).Rest) }),
		css.BindProp("--step", func(t *rx.Track) string { return item.Get(t).step }))
}

func (p sharesOf) draw(ctx context.Context, s *stage) h.Node {
	id := func(place sharePlace) string { return place.ID }
	same := func(a, b sharePlace) bool { return a == b }
	bar := opened(ctx, s.name, h.Div(heldTrack.Sheet(), h.ForSlice(p.places, id, same, func(_ context.Context, item rx.Read[sharePlace], index rx.Read[int]) h.Node {
		start := css.BindProp("--start", func(t *rx.Track) string { return percent(item.Get(t).start) })
		return h.Fragment(
			h.Span(shareInk.Sheet(), h.Data("part", item.Peek().ID), s.lit(item.Peek().ID), start, shareLook(item),
				css.BindProp("--size", func(t *rx.Track) string { return percent(item.Get(t).size) })),
			h.If(func(t *rx.Track) bool { return index.Get(t) > 0 }, func(context.Context) h.Node { return h.Span(heldCut.Sheet(), start) }))
	})))
	names := h.Div(shareNames.Sheet(), h.ForSlice(p.named, id, same, func(_ context.Context, item rx.Read[sharePlace], _ rx.Read[int]) h.Node {
		return h.Span(heldName.Sheet(), s.lit(item.Peek().ID),
			css.BindProp("--start", func(t *rx.Track) string { return percent(item.Get(t).start) }),
			css.BindProp("--room", func(t *rx.Track) string { return percent(item.Get(t).room) }),
			h.Text(func(t *rx.Track) string { return item.Get(t).Name }))
	}))
	// The slider says all of this already, and so does the table.
	list := h.Ul(shareList.Sheet(), h.Aria("hidden", "true"), h.Data("shares", ""), h.ForSlice(p.places, id, same, func(_ context.Context, item rx.Read[sharePlace], _ rx.Read[int]) h.Node {
		return h.Li(shareLine.Sheet(), s.lit(item.Peek().ID), h.Span(shareDot.Sheet(), shareLook(item)),
			h.Span(shareName.Sheet(), h.Text(func(t *rx.Track) string { return item.Get(t).Name })), h.T(" "),
			h.Span(shareValue.Sheet(), h.Text(func(t *rx.Track) string { return item.Get(t).Value })))
	}))
	return h.Fragment(
		h.Div(sharesRead.Sheet(), h.Div(h.Aria("hidden", "true"), bar), h.Div(h.Aria("hidden", "true"), names),
			s.readerBy(func(e h.Event, r h.Rect) string { return p.partAt(rx.Untracked(), e.OffsetX()/r.Width) })),
		list)
}
