// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/money"
)

// FlowKind says what an end of a flow stands for.
type FlowKind string

// The kinds. An ordinary end has none.
const (
	FlowPlain FlowKind = ""
	// FlowKept is what stayed.
	FlowKept FlowKind = "kept"
	// FlowDrawn was taken from what had been saved before.
	FlowDrawn FlowKind = "drawn"
	// FlowRest is everything that has no end of its own.
	FlowRest FlowKind = "rest"
)

// FlowEnd is one end of a flow: "Dining out", $4,941.29, "$1,137 more". Its amount is not below zero.
type FlowEnd struct {
	ID, Name, Note string
	Amount         money.Money
	Kind           FlowKind
	// Opens makes it a button for ShowpieceOpts.Choose.
	Opens bool
}

// FlowOpts parameterises FlowPicture.
type FlowOpts struct {
	// From and To each add up to Through, in the order they are drawn. Without From, the flow begins
	// at Through.
	From, To rx.Getter[[]FlowEnd]
	// Through is what everything passes: "Came in", $70,560.00.
	Through rx.Getter[FlowEnd]
	// Moved is asked once when the picture has become that of another Through. True says that the
	// person asked for it, and then the focus goes along: to the end they come from, or else to the
	// first one. May be nil.
	Moved func() bool
}

// FlowPicture draws money going from where it came to where it went, each ribbon as thick as its
// amount. On a phone the ends stand below each other, each with its share of the whole beginning
// where the one before ended. Pointing at an end inks its ribbon, and pressing it chooses it.
func FlowPicture(o FlowOpts) Picture {
	if o.From == nil {
		o.From = rx.Const([]FlowEnd(nil))
	}
	return Picture{parts: o.parts, bare: true, draw: o.draw}
}

func (o FlowOpts) parts(t *rx.Track) []PicturePart {
	var out []PicturePart
	add := func(ends ...FlowEnd) {
		for _, end := range ends {
			out = append(out, PicturePart{ID: end.ID, Name: end.Name, Value: FullAmount(end.Amount), Note: end.Note})
		}
	}
	add(o.From(t)...)
	whole := o.Through(t)
	whole.ID = "through " + whole.ID // an end can have its id in the picture before this one
	add(whole)
	add(o.To(t)...)
	return out
}

// The flow in lines of its own height: a drawing has room for the longer side and for some lines
// more, which the thick ribbons share.
const (
	flowSpare   = 5.0
	flowFewest  = 7.0
	flowMiddle  = 0.56 // where the bar has its middle: what is read out stands above it
	flowTallest = 0.78 // of the bar
)

func flowLines(from, to int) float64 { return max(float64(max(from, to)), flowFewest) + flowSpare }

// ribbon is an end with its place, all from 0 to 1.
type ribbon struct {
	end FlowEnd
	// side is where its name stands, bar where it meets the bar, both the middle of its thickness.
	side, bar, thick float64
	// low and size are its part of the whole on a phone.
	low, size float64
}

// flowScale returns how high the bar may be, so that both sides fit with a line for every name.
func flowScale(lines float64, sides ...[]float64) float64 {
	low, high := 0.0, flowTallest
	for range 40 {
		middle := (low + high) / 2
		fits := true
		for _, shares := range sides {
			fits = fits && sum(flowSlots(lines, middle, shares)) <= 1
		}
		if fits {
			low = middle
		} else {
			high = middle
		}
	}
	return low
}

// flowSlots are the heights the ends of a side take.
func flowSlots(lines, tall float64, shares []float64) []float64 {
	out := make([]float64, len(shares))
	for i, share := range shares {
		out[i] = max(share*tall+0.25/lines, 1/lines)
	}
	return out
}

func sum(all []float64) (total float64) {
	for _, one := range all {
		total += one
	}
	return total
}

func flowShares(ends []FlowEnd, through FlowEnd) []float64 {
	whole := PlotValue(through.Amount)
	out := make([]float64, len(ends))
	for i, end := range ends {
		if whole > 0 {
			out[i] = min(max(PlotValue(end.Amount)/whole, 0), 1)
		}
	}
	return out
}

// flowPlan is what plan returns.
type flowPlan struct {
	from, to []ribbon
	tall     float64
}

func sameFlowPlan(a, b flowPlan) bool {
	return a.tall == b.tall && slices.Equal(a.from, b.from) && slices.Equal(a.to, b.to)
}

// plan places the ends of both sides, and says how high the bar is.
func (o FlowOpts) plan(t *rx.Track) (from, to []ribbon, tall float64) {
	through, left, right := o.Through(t), o.From(t), o.To(t)
	lines := flowLines(len(left), len(right))
	a, b := flowShares(left, through), flowShares(right, through)
	tall = flowScale(lines, a, b)
	place := func(ends []FlowEnd, shares []float64) []ribbon {
		slots := flowSlots(lines, tall, shares)
		at, bar, low := (1-sum(slots))/2, flowMiddle-tall/2, 0.0
		out := make([]ribbon, len(ends))
		for i, end := range ends {
			thick := shares[i] * tall
			out[i] = ribbon{end: end, side: at + slots[i]/2, bar: bar + thick/2, thick: thick, low: low, size: shares[i]}
			at, bar, low = at+slots[i], bar+thick, low+shares[i]
		}
		return out
	}
	return place(left, a), place(right, b), tall
}

const wideFlow = "(min-width: 46rem)"

var (
	flowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-md)"),
			css.Container(wideFlow, css.Decls("grid-template-columns: minmax(0, 15rem) minmax(0, 1fr) 0.75rem minmax(0, 1fr) minmax(0, 17rem); gap: 0; height: calc(var(--lines) * 2rem)"),
				css.AttrSel(`[data-begins="true"]`, css.Decls("grid-template-columns: 0.75rem minmax(0, 1fr) minmax(0, 20rem)"))))
	}}
	flowSide = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: grid; margin: 0 calc(-1 * var(--fw-space-xs)); padding: 0; list-style: none; min-width: 0"),
			css.Container(wideFlow, css.Decls("display: block; margin: 0")))
	}}
	// The names, the ribbons and the bar in the middle glide by the same clock and arrive together. A
	// transition would also carry the names from the list of a phone to their ribbons.
	flowItem = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Container(wideFlow, css.Decls("position: absolute; inset: 0; pointer-events: none; translate: 0 var(--side)")))
	}}
	flowEnd = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--fw-space-2xs) var(--fw-space-md); box-sizing: border-box; width: 100%; margin: 0; padding: var(--fw-space-xs) var(--fw-space-xs); border: none; border-radius: var(--fw-radius-sm); background: none; font: inherit; line-height: var(--fw-leading-tight); text-align: start; color: inherit"),
			css.AttrSel(`[type="button"]`, css.Decls("cursor: pointer"), css.Media("(hover: hover)", css.Hover(css.Decls("background: var(--fw-surface-hover); --flow-track-ring: inset 0 0 0 1px var(--fw-border-strong)")))),
			css.Container(wideFlow, css.Decls("position: absolute; inset-block-start: 0; height: 1.75rem; margin-block-start: -0.875rem; flex-wrap: nowrap; align-items: center; padding: 0 var(--fw-space-sm); pointer-events: auto")), ds.FocusRing)
	}}
	flowName = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 1 1 6rem; min-width: 0; overflow-wrap: break-word; color: var(--fw-fg-soft)"),
			css.Container(wideFlow, css.Decls("overflow: hidden; text-overflow: ellipsis; white-space: nowrap")))
	}}
	flowAmount = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin-inline-start: auto; font-weight: var(--fw-weight-semibold); font-variant-numeric: tabular-nums lining-nums; white-space: nowrap; text-align: end"),
			css.AttrSel(`[data-kind="kept"]`, css.Decls("color: var(--fw-emerald)")), css.AttrSel(`[data-kind="drawn"]`, css.Decls("color: var(--fw-amber)")))
	}}
	// On a wide drawing the note is read out above the bar, and stays there for a screen reader.
	flowNote = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 1 0 100%; font-size: var(--fw-text-sm); color: var(--fw-muted)"),
			css.Container(wideFlow, css.Decls("position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap")))
	}}
	flowTrack = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 1 0 100%; position: relative; height: 0.625rem; overflow: clip; background: var(--flow-track, var(--fw-border)); box-shadow: var(--flow-track-ring, none)"), css.Media(forced, ownInk), css.Container(wideFlow, css.Decls("display: none")))
	}}
	flowInk = `--flow: var(--fw-chart-8)`
	inks    = func() []css.Rule {
		return []css.Rule{css.Decls(flowInk), css.AttrSel(`[data-kind="kept"]`, css.Decls("--flow: var(--fw-chart-1)")),
			css.AttrSel(`[data-kind="in"]`, css.Decls("--flow: var(--fw-chart-1)")), css.AttrSel(`[data-kind="drawn"]`, css.Decls("--flow: var(--fw-amber)")),
			css.AttrSel(`[data-kind="rest"]`, css.Decls("--flow: var(--fw-border-strong)"))}
	}
	flowPart = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(inks(), css.Decls("position: absolute; inset: 0; transform-origin: 0 50%; translate: var(--low) 0; scale: var(--size) 1; background: var(--flow)"),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("translate var(--fw-duration-long) var(--fw-ease-out), scale var(--fw-duration-long) var(--fw-ease-out)")))...)
	}}
	flowPlot = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: none"), css.Container(wideFlow, css.Decls("display: block; position: relative; pointer-events: none")))
	}}
	flowRibbon = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(inks(), css.Decls("fill: var(--flow); fill-opacity: 0.34; pointer-events: auto"),
			css.AttrSel(`[data-press="true"]`, css.Decls("cursor: pointer")),
			css.AttrSel(`[data-on="true"]`, css.Decls("fill-opacity: 0.8")), css.AttrSel(`[data-on="dim"]`, css.Decls("fill-opacity: 0.12")),
			css.Media("(prefers-reduced-motion: no-preference)", css.Transition("fill-opacity var(--fw-duration-fast) var(--fw-ease)")))...)
	}}
	flowRoot = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(inks(), css.Decls("fill: var(--flow)"))...)
	}}
	flowThrough = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; min-width: 0; border-block-end: 0.1875rem solid var(--fw-fg); padding-block-end: var(--fw-space-2xs)"),
			css.Container(wideFlow, css.Decls("border: none; padding: 0")))
	}}
	flowBar = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: none"), css.Container(wideFlow, css.Decls("display: block; position: absolute; inset: 0; translate: 0 6%; scale: 1 var(--tall); background: var(--fw-fg)")))
	}}
	// What is read out on a wide drawing: the whole, or the end somebody points at.
	flowSays = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: none"),
			css.Container(wideFlow, css.Decls("display: grid; justify-items: center; position: absolute; inset-block-start: 0; inset-inline-start: 50%; translate: -50% 0; width: max-content; max-width: 16rem; line-height: var(--fw-leading-tight); text-align: center; pointer-events: none"),
				css.AttrSel(`[data-begins="true"]`, css.Decls("inset-inline-start: 0; translate: none; justify-items: start; text-align: start"))))
	}}
	flowSum = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 var(--fw-space-md); font-weight: var(--fw-weight-semibold)"),
			css.Container(wideFlow, css.Decls("position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap")))
	}}
)

// flowPath is a ribbon from the edge of its side at x = 0 to the bar at x = 1, or the other way
// round. at has its two middles and its thickness.
func flowPath(at []float64, mirrored bool) string {
	side, bar, half := at[0], at[1], max(at[2], 0.0015)/2
	x0, x1 := "0", "1000"
	if mirrored {
		x0, x1 = x1, x0
	}
	n := func(v float64) string { return strconv.FormatFloat(v*1000, 'f', 1, 64) }
	var d strings.Builder
	d.WriteString("M" + x0 + " " + n(side-half) + "C500 " + n(side-half) + " 500 " + n(bar-half) + " " + x1 + " " + n(bar-half))
	d.WriteString("L" + x1 + " " + n(bar+half) + "C500 " + n(bar+half) + " 500 " + n(side+half) + " " + x0 + " " + n(side+half) + "Z")
	return d.String()
}

func (o FlowOpts) draw(ctx context.Context, s *stage) h.Node {
	before := ""
	// Another whole is another picture. It is drawn anew, instead of bending into something else.
	return h.Key(func(t *rx.Track) string { return o.Through(t).ID }, func(ctx context.Context, whole string) h.Node {
		begins := func(t *rx.Track) string { return boolText(len(o.From(t)) == 0) }
		// Every ribbon and every name asks for the plan, and finding the height of the bar takes long.
		plan := rx.NewMemoEqual(ctx, sameFlowPlan, func(t *rx.Track) flowPlan {
			from, to, tall := o.plan(t)
			return flowPlan{from, to, tall}
		}).Get
		from := func(t *rx.Track) []ribbon { return plan(t).from }
		to := func(t *rx.Track) []ribbon { return plan(t).to }
		plot, last := &h.ElRef{}, before
		before = whole
		return opened(ctx, s.name+" ink "+whole, h.Div(flowStyle.Sheet(), h.Ref(plot), h.BindAttr("data-begins", begins), h.OnMount(func(_ context.Context, el *h.ElRef) { o.arrive(s, el, last) }),
			css.BindProp("--lines", func(t *rx.Track) string {
				return strconv.FormatFloat(flowLines(len(o.From(t)), len(o.To(t))), 'f', 0, 64)
			}),
			h.If(func(t *rx.Track) bool { return len(o.From(t)) > 0 }, func(ctx context.Context) h.Node {
				return h.Fragment(flowEnds(ctx, s, plot, from, true), flowRibbons(ctx, s, plot, from, true))
			}),
			o.middle(ctx, s, plot, begins, func(t *rx.Track) float64 { return plan(t).tall }),
			flowRibbons(ctx, s, plot, to, false), flowEnds(ctx, s, plot, to, false)))
	})
}

// arrive forgets what was pointed at in the picture before, and takes the focus along. It does not ink
// the end that gets it, because nobody has pointed there yet.
func (o FlowOpts) arrive(s *stage, plot *h.ElRef, last string) {
	s.pointed.Set("")
	if o.Moved == nil || !o.Moved() {
		return
	}
	ends := plot.FindAll("button[data-end]")
	if len(ends) == 0 {
		return
	}
	at := max(slices.IndexFunc(ends, func(el *h.ElRef) bool { return el.Data("end") == last }), 0)
	ends[at].Focus()
	s.pointed.Set("")
}

// middle is the bar everything passes, with what is read out above it.
func (o FlowOpts) middle(ctx context.Context, s *stage, plot *h.ElRef, begins rx.Getter[string], height rx.Getter[float64]) h.Node {
	v := visitOf(ctx)
	tall := v.glide(ctx, func() bool { return v.moves(plot) }, func(t *rx.Track) []float64 { return []float64{height(t)} })
	whole := func(t *rx.Track) PicturePart {
		end := o.Through(t)
		return PicturePart{ID: end.ID, Name: end.Name, Value: FullAmount(end.Amount), Note: end.Note}
	}
	now := func(t *rx.Track) PicturePart {
		if part, pointed := s.active(t); pointed {
			return part
		}
		return whole(t)
	}
	return h.Div(flowThrough.Sheet(),
		h.P(plainStyle.Sheet(), flowSum.Sheet(), h.Span(h.Text(func(t *rx.Track) string { return whole(t).Name })), h.T(" "), h.Span(flowAmount.Sheet(), h.Text(func(t *rx.Track) string { return whole(t).Value }))),
		h.Div(flowBar.Sheet(), h.Aria("hidden", "true"), css.BindProp("--tall", func(t *rx.Track) string { return percent(tall(t)[0]) })),
		h.Div(flowSays.Sheet(), h.Aria("hidden", "true"), h.Data("reads", ""), h.BindAttr("data-begins", begins),
			h.Span(readName.Sheet(), h.Text(func(t *rx.Track) string { return now(t).Name })),
			h.Span(readValue.Sheet(), h.Text(func(t *rx.Track) string { return now(t).Value })),
			h.Span(readName.Sheet(), h.Text(func(t *rx.Track) string { return now(t).Note }))))
}

// inked says whether an end is the one somebody points at, or fades behind it.
func (s *stage) inked(id string) h.Item {
	return h.BindAttr("data-on", func(t *rx.Track) string {
		part, pointed := s.active(t)
		switch {
		case !pointed:
			return "false"
		case part.ID == id:
			return "true"
		}
		return "dim"
	})
}

// points lets the pointer ink an end.
func (s *stage) points(id string) h.Item {
	return h.Group(h.OnPointerEnter(func(h.Event) { s.pointed.Set(id) }), h.OnPointerLeave(func(h.Event) { s.pointed.Set("") }))
}

func sameRibbon(a, b ribbon) bool { return a == b }

func ribbonID(r ribbon) string { return r.end.ID }

// flowKind is the kind of an end for its colour. What comes in is green, as everywhere.
func flowKind(r ribbon, from bool) string {
	if from && r.end.Kind == FlowPlain {
		return "in"
	}
	return string(r.end.Kind)
}

// flowRibbons are the ribbons of a side. They glide to the thickness and the place they get. Each is
// a drawing of its own, because one that is added to a drawing later does not show:
// monstercameron/GoWebFrameWerks#234.
func flowRibbons(ctx context.Context, s *stage, plot *h.ElRef, side rx.Getter[[]ribbon], from bool) h.Node {
	v := visitOf(ctx)
	return h.Div(flowPlot.Sheet(), h.Aria("hidden", "true"),
		h.ForSlice(side, ribbonID, sameRibbon, func(ctx context.Context, item rx.Read[ribbon], _ rx.Read[int]) h.Node {
			id := item.Peek().end.ID
			at := v.glide(ctx, func() bool { return v.moves(plot) }, func(t *rx.Track) []float64 {
				r := item.Get(t)
				return []float64{r.side, r.bar, r.thick}
			})
			kind := h.BindAttr("data-kind", func(t *rx.Track) string { return flowKind(item.Get(t), from) })
			return svgSheet(
				h.Path(flowRibbon.Sheet(), kind, s.inked(id), s.points(id), h.BindAttr("data-press", func(t *rx.Track) string { return boolText(s.choose != nil && item.Get(t).end.Opens) }),
					h.BindAttr("d", func(t *rx.Track) string { return flowPath(at(t), !from) }), h.OnClick(func(h.Event) {
						if s.choose != nil && item.Peek().end.Opens {
							s.choose(id)
						}
					})),
				h.Path(flowRoot.Sheet(), kind, h.BindAttr("d", func(t *rx.Track) string { return flowMark(at(t), !from) })))
		}))
}

// flowMark is the short thick end of a ribbon beside its name.
func flowMark(at []float64, mirrored bool) string {
	half := max(at[2], 0.003) / 2
	x := "0"
	if mirrored {
		x = "986"
	}
	n := func(v float64) string { return strconv.FormatFloat(v*1000, 'f', 1, 64) }
	return "M" + x + " " + n(at[0]-half) + "h14V" + n(at[0]+half) + "h-14Z"
}

func flowEnds(ctx context.Context, s *stage, plot *h.ElRef, side rx.Getter[[]ribbon], from bool) h.Node {
	v := visitOf(ctx)
	return h.Ul(flowSide.Sheet(), h.Role("list"), h.ForSlice(side, ribbonID, sameRibbon, func(ctx context.Context, item rx.Read[ribbon], _ rx.Read[int]) h.Node {
		at := v.glide(ctx, func() bool { return v.moves(plot) }, func(t *rx.Track) []float64 { return []float64{item.Get(t).side} })
		return h.Li(flowItem.Sheet(), css.BindProp("--side", func(t *rx.Track) string { return percent(at(t)[0]) }), s.flowEnd(item, from))
	}))
}

// flowEnd is the name and the amount of an end. It is a button when it leads somewhere.
func (s *stage) flowEnd(item rx.Read[ribbon], from bool) h.Node {
	id := item.Peek().end.ID
	end := func(t *rx.Track) FlowEnd { return item.Get(t).end }
	kind := h.BindAttr("data-kind", func(t *rx.Track) string { return flowKind(item.Get(t), from) })
	share := func(name string, pick func(ribbon) float64) h.Item {
		return css.BindProp(name, func(t *rx.Track) string { return percent(pick(item.Get(t))) })
	}
	items := func() []h.Item {
		return []h.Item{
			flowEnd.Sheet(), s.inked(id), s.points(id),
			h.Span(flowName.Sheet(), h.Text(func(t *rx.Track) string { return end(t).Name })), h.T(" "),
			h.Span(flowAmount.Sheet(), kind, h.Text(func(t *rx.Track) string { return FullAmount(end(t).Amount) })),
			h.If(func(t *rx.Track) bool { return end(t).Note != "" }, func(context.Context) h.Node {
				return h.Fragment(h.T(" "), h.Span(flowNote.Sheet(), h.Text(func(t *rx.Track) string { return end(t).Note })))
			}),
			h.Span(flowTrack.Sheet(), h.Aria("hidden", "true"), h.Span(flowPart.Sheet(), kind,
				share("--low", func(r ribbon) float64 { return r.low }), share("--size", func(r ribbon) float64 { return r.size }))),
		}
	}
	return h.IfElse(func(t *rx.Track) bool { return s.choose != nil && end(t).Opens }, func(context.Context) h.Node {
		return h.Button(append(items(), h.Type("button"), keepOnPaper(), h.Data("end", id), h.OnClick(func(h.Event) { s.choose(id) }),
			h.OnFocus(func(h.Event) { s.pointed.Set(id) }), h.OnBlur(func(h.Event) { s.pointed.Set("") }))...)
	}, func(context.Context) h.Node { return h.Div(items()...) })
}
