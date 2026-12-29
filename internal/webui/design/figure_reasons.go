// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"math"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Reason is one cause of a change: "Investments", $640.00. Text stands in for the amount where a
// plain one would mislead.
type Reason struct {
	ID, Name, Note string
	Amount         money.Money
}

// ReasonsOpts parameterises ReasonsPicture.
type ReasonsOpts struct {
	// From and To are the amounts before and after, each with its name, such as "Nov 30".
	From, To rx.Getter[Reason]
	// Reasons add up to the difference, in the order they are drawn.
	Reasons rx.Getter[[]Reason]
}

// ReasonsPicture draws how one amount became another: each reason takes the level up or down from
// where the one before left it. Side by side where there is room, below each other on a phone.
// Pressing a reason chooses it.
func ReasonsPicture(o ReasonsOpts) Picture {
	return Picture{parts: o.parts, bare: true, draw: o.draw}
}

const (
	fromID = "from"
	toID   = "to"
)

func (o ReasonsOpts) parts(t *rx.Track) []PicturePart {
	from, to := o.From(t), o.To(t)
	out := []PicturePart{{ID: fromID, Name: from.Name, Value: FullAmount(from.Amount), Note: from.Note}}
	for _, r := range o.Reasons(t) {
		out = append(out, PicturePart{ID: r.ID, Name: r.Name, Value: signed(r.Amount), Note: r.Note, Tone: gain(r.Amount)})
	}
	return append(out, PicturePart{ID: toID, Name: to.Name, Value: FullAmount(to.Amount), Note: to.Note})
}

func signed(m money.Money) string {
	if m.Amount > 0 {
		return "+" + FullAmount(m)
	}
	return FullAmount(m)
}

func gain(m money.Money) Tone {
	if m.Amount > 0 {
		return Good
	}
	return Plain
}

// step is a reason with its place on the drawing, both levels from 0 at the bottom to 1.
type step struct {
	part      PicturePart
	low, size float64
	level     float64 // where it ends
	kind      string  // "level" for the amounts before and after, else "up" or "down"
}

func (o ReasonsOpts) steps(t *rx.Track) []step {
	parts := o.parts(t)
	reasons := o.Reasons(t)
	at := PlotValue(o.From(t).Amount)
	levels := []float64{at}
	low, high := at, at
	for _, r := range reasons {
		at += PlotValue(r.Amount)
		levels = append(levels, at)
		low, high = min(low, at), max(high, at)
	}
	last := PlotValue(o.To(t).Amount)
	levels = append(levels, last)
	low, high = min(low, last), max(high, last)
	span := max(high-low, 0.01)
	place := func(v float64) float64 { return 0.04 + 0.92*(v-low)/span }
	out := make([]step, len(parts))
	for i, part := range parts {
		s := step{part: part, level: place(levels[i]), kind: "level"}
		s.low = s.level
		if i > 0 && i < len(parts)-1 {
			before := place(levels[i-1])
			s.low, s.size, s.kind = min(before, s.level), math.Abs(s.level-before), "up"
			if s.level < before {
				s.kind = "down"
			}
		}
		out[i] = s
	}
	return out
}

// wideReasons is measured in the size of the type of reasonsRoom, which grows with the amounts: they stand side
// by side only where none of them reaches into the next one.
const wideReasons = "(min-width: 42em)"

// room is the size of the type that makes wideReasons as wide as the amounts need, in rem.
func (o ReasonsOpts) room(t *rx.Track) string {
	parts, longest := o.parts(t), 0
	for _, part := range parts {
		longest = max(longest, len([]rune(part.Value)))
	}
	const letter, gap = 0.52, 0.5
	needs := float64(len(parts)) * (letter*float64(longest) + gap)
	return strconv.FormatFloat(max(1, needs/42), 'f', 3, 64) + "rem"
}

var (
	reasonsRoom  = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("container-type: inline-size; font-size: var(--room)")) }}
	reasonsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; margin: 0; padding: 0; list-style: none; font-size: var(--fw-text-base)"),
			css.Container(wideReasons, css.Decls("grid-auto-flow: column; grid-auto-columns: minmax(0, 1fr)")))
	}}
	reasonItem = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("display: grid; min-width: 0")) }}
	reasonBox  = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: baseline; gap: var(--fw-space-2xs) var(--fw-space-md); width: 100%; margin: 0; padding: var(--fw-space-xs) 0; border: none; border-radius: var(--fw-radius-sm); background: none; font: inherit; line-height: var(--fw-leading-tight); text-align: start; color: inherit"),
			css.AttrSel(`[type="button"]`, css.Decls("cursor: pointer"), css.Media("(hover: hover)", css.Hover(css.Decls("background: var(--fw-surface-alt)")))),
			css.Container(wideReasons, css.Decls("grid-template-columns: minmax(0, 1fr); grid-template-rows: auto auto 1fr; gap: 0; justify-items: center; align-content: start; padding: var(--fw-space-xs) 0; text-align: center")),
			css.Container(slimList, css.Decls("grid-template-columns: minmax(0, 1fr)")), ds.FocusRing)
	}}
	reasonName = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0; overflow-wrap: anywhere; color: var(--fw-fg-soft)"),
			css.Container(wideReasons, css.Decls("order: 3; padding: var(--fw-space-xs) var(--fw-space-2xs) 0; font-size: var(--fw-text-sm)")))
	}}
	reasonAmount = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("font-weight: var(--fw-weight-semibold); font-variant-numeric: tabular-nums lining-nums; white-space: nowrap"),
			css.Container(wideReasons, css.Decls("order: 1; padding-block-end: var(--fw-space-sm)")))...)
	}}
	// The bar lies on its side on a phone and stands on a wide screen. Both take the same two shares.
	// They glide by themselves: a transition would also carry the bar from one arrangement to the other
	// when the screen is turned, bent on its way.
	reasonTrack = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; position: relative; width: 100%; height: 0.875rem; overflow: clip"),
			// The thin line reaches into the next column.
			css.Container(wideReasons, css.Decls("order: 2; height: 13rem; overflow: visible clip")))
	}}
	reasonBar = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; transform-origin: 0 50%; translate: var(--low) 0; scale: var(--size) 1; background: var(--fw-chart-1)"),
			css.AttrSel(`[data-kind="down"]`, css.Decls("background: var(--fw-chart-3)")),
			css.AttrSel(`[data-kind="level"]`, css.Decls("scale: none; border-inline-start: 0.1875rem solid var(--fw-fg); background: none")),
			css.Container(wideReasons, css.Decls("inset: 0 22%; transform-origin: 50% 100%; translate: 0 var(--up); scale: 1 var(--size)"),
				css.AttrSel(`[data-kind="level"]`, css.Decls("inset: 0; border-inline-start: none; border-block-end: 0.1875rem solid var(--fw-fg)"))))
	}}
	// A thin line carries the level over to the next reason.
	reasonLink = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: none"),
			css.Container(wideReasons, css.Decls("display: block; position: absolute; inset-block: 0; inset-inline: 22% -22%; border-block-end: var(--fw-border-width) solid var(--fw-border-strong); translate: 0 var(--level)")))
	}}
)

func (o ReasonsOpts) draw(ctx context.Context, s *stage) h.Node {
	return opened(ctx, s.name+" ink", h.Div(reasonsRoom.Sheet(), css.BindProp("--room", o.room), h.Ol(reasonsStyle.Sheet(), h.Role("list"), h.ForSlice(o.steps, func(st step) string { return st.part.ID }, func(a, b step) bool { return a == b },
		func(ctx context.Context, item rx.Read[step], _ rx.Read[int]) h.Node {
			return h.Li(reasonItem.Sheet(), o.reason(ctx, s, item))
		}))))
}

// reason is one column or row. It is a button when it leads somewhere.
func (o ReasonsOpts) reason(ctx context.Context, s *stage, item rx.Read[step]) h.Node {
	v, track := visitOf(ctx), &h.ElRef{}
	part := func(t *rx.Track) PicturePart { return item.Get(t).part }
	kind := h.BindAttr("data-kind", func(t *rx.Track) string { return item.Get(t).kind })
	at := v.glide(ctx, func() bool { return v.moves(track) }, func(t *rx.Track) []float64 {
		now := item.Get(t)
		return []float64{now.low, now.size, now.level}
	})
	share := func(name string, which int, sign float64) h.Item {
		return css.BindProp(name, func(t *rx.Track) string { return percent(sign * at(t)[which]) })
	}
	link := h.Fragment()
	if item.Peek().part.ID != toID {
		link = h.Span(reasonLink.Sheet(), h.Data("link", ""))
	}
	items := []h.Item{reasonBox.Sheet(),
		h.Span(reasonName.Sheet(), h.Text(func(t *rx.Track) string { return part(t).Name })), h.T(" "),
		h.Span(reasonAmount.Sheet(), toneAttr(func(t *rx.Track) Tone { return part(t).Tone }), h.Text(func(t *rx.Track) string { return part(t).Value })),
		h.Span(reasonTrack.Sheet(), h.Ref(track), h.Aria("hidden", "true"), share("--low", 0, 1), share("--up", 0, -1), share("--size", 1, 1), share("--level", 2, -1),
			link, h.Span(reasonBar.Sheet(), kind))}
	id := item.Peek().part.ID
	if s.choose == nil || id == fromID || id == toID {
		return h.Div(items...)
	}
	return h.Button(append(items, h.Type("button"), keepOnPaper(), h.OnClick(func(h.Event) { s.choose(id) }))...)
}
