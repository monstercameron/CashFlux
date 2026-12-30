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
)

var (
	// Each layer is thinned ink under an edge of full ink, so that neighbours can be told apart by
	// those who see few colours or little contrast.
	bandStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(inkRules(), css.Decls("fill: color-mix(in srgb, var(--ink) 30%, var(--fw-surface-elev)); "), faintBand, bandTurns)...)
	}}
	bandEdge = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(inkRules(), css.Decls("fill: none; stroke: var(--ink); stroke-width: 2; stroke-linejoin: round; vector-effect: non-scaling-stroke"), faintBand, bandTurns)...)
	}}
	sumStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("fill: none; stroke: var(--fw-fg); stroke-width: 2.5; stroke-linejoin: round; stroke-linecap: round; vector-effect: non-scaling-stroke"))
	}}
	tagStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 0; inset-inline-start: 0; translate: var(--back) -50%; padding: 0.1em 0.35em; border-radius: var(--fw-radius-sm); background: color-mix(in srgb, var(--fw-surface-elev) 82%, transparent); font-size: var(--fw-text-sm); font-weight: var(--fw-weight-medium); line-height: 1.1; white-space: nowrap; color: var(--fw-fg)"),
			css.Container(slimPicture, css.Decls("display: none")))
	}}
	flagText = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("position: absolute; inset-block-end: calc(100% + var(--fw-space-sm) + var(--berth, 0) * 1.625rem); inset-inline-start: 0; translate: var(--back) 0; padding: 0.1em 0.35em; border-radius: var(--fw-radius-sm); background: color-mix(in srgb, var(--fw-surface-elev) 82%, transparent); font-size: var(--fw-text-sm); font-weight: var(--fw-weight-semibold); line-height: 1.2; white-space: nowrap"),
			css.Container(smallPlot, append(berthRules("small"), css.AttrSel(`[data-small="none"]`, css.Decls("display: none")))...),
			css.Container(slimPicture, css.AttrSel(`[data-last="false"]`, css.Decls("display: none"))),
			css.Container(midPlot, append(berthRules("mid"), css.AttrSel(`[data-mid="none"]`, css.Decls("display: none")))...),
			css.Container(widePlot, append(berthRules("wide"), css.AttrSel(`[data-wide="none"]`, css.Decls("display: none")))...))...)
	}}
	// With large text on a phone it would lie over the amounts of the axis.
	lineTagStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Container(slimList, css.Decls("display: none")))
	}}
	keyStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; gap: var(--fw-space-2xs) var(--fw-space-md); margin: 0; padding: var(--fw-space-xs) 0 0; list-style: none; font-size: var(--fw-text-sm); color: var(--fw-fg-soft)"),
			css.Container(slimPicture, css.AttrSel(`[data-other="false"]`, css.Decls("display: none"))))
	}}
	keyLine = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-block; width: 1.5em; margin-inline-end: 0.4em; border-block-start: var(--fw-border-width-strong) dotted var(--fw-border-strong); vertical-align: 0.25em"))
	}}
	keyDot = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(inkRules(), css.Decls("display: inline-block; box-sizing: border-box; width: 0.875em; height: 0.875em; margin-inline-end: 0.4em; border-block-start: 0.1875em solid var(--ink); background: color-mix(in srgb, var(--ink) 30%, var(--fw-surface-elev)); vertical-align: -0.1em"))...)
	}}
)

// inkRules turn data-ink into a colour of the charts.
func inkRules() []css.Rule {
	var out []css.Rule
	for i := range 8 {
		n := strconv.Itoa(i + 1)
		out = append(out, css.AttrSel(`[data-ink="`+n+`"]`, css.Decls("--ink: var(--fw-chart-"+n+")")))
	}
	return out
}

// berthRules lift the words of a mark by some lines.
func berthRules(window string) []css.Rule {
	var out []css.Rule
	for line := 1; line < highest; line++ {
		n := strconv.Itoa(line)
		out = append(out, css.AttrSel(`[data-`+window+`="`+n+`"]`, css.Decls("--berth: "+n)))
	}
	return out
}

func (at berth) attr() string {
	if !at.there {
		return "none"
	}
	return strconv.Itoa(at.line)
}

func (b *bandsPicture) draw(ctx context.Context, s *stage) h.Node {
	plot := &h.ElRef{}
	v := visitOf(ctx)
	moves := func() bool { return v.moves(plot) }
	// While a slider moves, a way with other days bends into the next one. A chosen stretch does not.
	bend := func(ctx context.Context, sides int, target rx.Getter[[]float64]) rx.Getter[[]float64] {
		if b.Other == nil {
			return v.glide(ctx, moves, target)
		}
		return v.travel(ctx, moves, target, resampled(sides))
	}
	picked := rx.New("")
	on := func(id string) h.Item {
		return h.BindAttr("data-on", func(t *rx.Track) string { return boolText(b.stands(t, picked.Get(t), id)) })
	}
	line, other := bend(ctx, 1, b.outline), h.Fragment()
	if b.Other != nil {
		other = strokeOf(v.glide(ctx, moves, func(t *rx.Track) []float64 { return b.along(t, b.Other(t)) }), true)
	}
	ink := h.Div(inkStyle.Sheet(), opened(ctx, s.name+" ink",
		h.If(func(t *rx.Track) bool { return len(b.layers(t)) == 0 }, func(ctx context.Context) h.Node { return washOf(ctx, line) }),
		h.ForSlice(b.layers, func(l layer) string { return l.band.ID }, func(a, z layer) bool { return a.band.Ink == z.band.Ink }, func(ctx context.Context, item rx.Read[layer], _ rx.Read[int]) h.Node {
			id := item.Peek().band.ID
			edges := bend(ctx, 2, func(t *rx.Track) []float64 { return b.edges(t, id) })
			return svgSheet(h.Path(bandStyle.Sheet(), h.BindAttr("data-ink", func(t *rx.Track) string { return strconv.Itoa(int(item.Get(t).band.Ink)) }),
				h.Data("band", id), on(id), h.BindAttr("d", func(t *rx.Track) string { return shut(path(edges(t), false)) })))
		}),
		// The lower edges come last: a layer that has come to nothing does not colour the one below it.
		h.ForSlice(func(t *rx.Track) []layer { all := b.layers(t); slices.Reverse(all); return all }, func(l layer) string { return l.band.ID }, func(a, z layer) bool { return a.band.Ink == z.band.Ink },
			func(ctx context.Context, item rx.Read[layer], _ rx.Read[int]) h.Node {
				id := item.Peek().band.ID
				edge := bend(ctx, 1, func(t *rx.Track) []float64 { all := b.edges(t, id); return all[:len(all)/2] })
				return svgSheet(h.Path(bandEdge.Sheet(), h.BindAttr("data-ink", func(t *rx.Track) string { return strconv.Itoa(int(item.Get(t).band.Ink)) }), on(id),
					h.BindAttr("d", func(t *rx.Track) string { return path(edge(t), false) })))
			}),
		other,
		svgSheet(h.Path(sumStyle.Sheet(), h.BindAttr("d", func(t *rx.Track) string { return path(line(t), false) })))))
	return h.Div(
		h.Div(plotStyle.Sheet(), h.Data("plot", ""), h.Ref(plot), ink, paper(b.scaleOf), ruleAmounts(ctx, b.scaleOf, b.money, b.figures), b.names(), b.lineTag(ctx, s), b.flagged(ctx), s.veil(b.spot), s.pointer(b.spot), s.reader()),
		days(b.dayLabels), b.key(ctx), b.legend(picked))
}

func shut(d string) string {
	if d == "" {
		return d
	}
	return d + "Z"
}

// names stand on their bands.
func (b *bandsPicture) names() h.Node {
	named := func(t *rx.Track) []tag {
		var out []tag
		for _, g := range b.tags(t) {
			if g.room {
				out = append(out, g)
			}
		}
		return out
	}
	return h.ForSlice(named, func(g tag) string { return g.id }, func(a, z tag) bool { return a == z }, func(ctx context.Context, item rx.Read[tag], _ rx.Read[int]) h.Node {
		return h.Div(layerPlace.Sheet(), h.Aria("hidden", "true"), appears(ctx, "tag "+item.Peek().id),
			placed(func(t *rx.Track) float64 { return item.Get(t).x }, func(t *rx.Track) float64 { return item.Get(t).y }),
			// The further right it stands, the more of it lies to the left of its place: it stays inside.
			h.Span(tagStyle.Sheet(), h.Data("tag", ""), css.BindProp("--back", func(t *rx.Track) string { return "-" + percent(item.Get(t).x) }), h.Text(func(t *rx.Track) string { return item.Get(t).text })))
	})
}

// lineTag is the name of the line. It makes way for a chosen stretch, whose ends would run through it.
func (b *bandsPicture) lineTag(ctx context.Context, s *stage) h.Node {
	if b.LineName.Zero() {
		return h.Fragment()
	}
	return h.If(func(t *rx.Track) bool { _, _, found := b.named(t); return found && !s.stretched(t) }, func(ctx context.Context) h.Node {
		return h.Div(layerPlace.Sheet(), h.Aria("hidden", "true"), appears(ctx, "line name"),
			placed(func(t *rx.Track) float64 { x, _, _ := b.named(t); return x }, func(t *rx.Track) float64 { _, y, _ := b.named(t); return y }),
			h.Div(markPoint.Sheet(), h.Span(flagText.Sheet(), lineTagStyle.Sheet(), h.Data("line-name", ""), css.BindProp("--back", rx.Const("-50%")), b.LineName.Node(ctx))))
	})
}

// key names the bands without room for their name, and the other line.
func (b *bandsPicture) key(ctx context.Context) h.Node {
	thin := func(t *rx.Track) []tag {
		var out []tag
		for _, g := range b.tags(t) {
			if !g.room {
				out = append(out, g)
			}
		}
		return out
	}
	other := h.Fragment()
	if b.Other != nil && !b.OtherName.Zero() {
		other = h.If(func(t *rx.Track) bool { return len(b.other(t)) > 0 }, func(context.Context) h.Node {
			return h.Li(h.Span(keyLine.Sheet()), b.OtherName.Node(ctx))
		})
	}
	return h.If(func(t *rx.Track) bool { return len(thin(t)) > 0 || len(b.other(t)) > 0 }, func(context.Context) h.Node {
		return h.Ul(keyStyle.Sheet(), h.Aria("hidden", "true"), h.BindAttr("data-other", func(t *rx.Track) string { return boolText(len(b.other(t)) > 0) }), other, h.ForSlice(thin, func(g tag) string { return g.id }, func(a, z tag) bool { return a.text == z.text && a.ink == z.ink },
			func(_ context.Context, item rx.Read[tag], _ rx.Read[int]) h.Node {
				return h.Li(keyThin.Sheet(), h.Span(keyDot.Sheet(), h.BindAttr("data-ink", func(t *rx.Track) string { return strconv.Itoa(int(item.Get(t).ink)) })),
					h.Text(func(t *rx.Track) string { return item.Get(t).text }))
			}))
	})
}

// flagged draws the marks on the line, with words where there is room.
func (b *bandsPicture) flagged(ctx context.Context) h.Node {
	return h.ForSlice(b.flags, func(f flag) string { return dayID(f.mark.Day) + f.mark.Text }, func(a, z flag) bool { return a == z }, func(ctx context.Context, item rx.Read[flag], _ rx.Read[int]) h.Node {
		tone := toneAttr(func(t *rx.Track) Tone { return item.Get(t).mark.Tone })
		return h.Div(layerPlace.Sheet(), h.Aria("hidden", "true"), appears(ctx, "flag "+dayID(item.Peek().mark.Day)),
			placed(func(t *rx.Track) float64 { return item.Get(t).x }, func(t *rx.Track) float64 { return item.Get(t).y }),
			h.Div(markPoint.Sheet(), h.Div(dotStyle.Sheet(), tone),
				h.Span(flagText.Sheet(), tone, h.BindAttr("data-wide", func(t *rx.Track) string { return item.Get(t).wide.attr() }),
					h.BindAttr("data-mid", func(t *rx.Track) string { return item.Get(t).mid.attr() }),
					h.BindAttr("data-small", func(t *rx.Track) string { return item.Get(t).small.attr() }),
					h.BindAttr("data-last", func(t *rx.Track) string { return boolText(item.Get(t).last) }),
					css.BindProp("--back", func(t *rx.Track) string { return "-" + percent(item.Get(t).x) }),
					h.Text(func(t *rx.Track) string { return item.Get(t).mark.Text }))))
	})
}
