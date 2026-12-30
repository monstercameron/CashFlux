// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// path writes an outline for an SVG of 1000 by 1000. closed goes on along the lower edge.
func path(outline []float64, closed bool) string {
	if len(outline) < 4 {
		return ""
	}
	var d strings.Builder
	d.Grow(len(outline)*8 + 24)
	var buf [32]byte
	writeNum := func(v float64) { d.Write(strconv.AppendFloat(buf[:0], v*1000, 'f', 1, 64)) }
	for i := 0; i+1 < len(outline); i += 2 {
		if i == 0 {
			d.WriteByte('M')
		} else {
			d.WriteByte('L')
		}
		writeNum(outline[i])
		d.WriteByte(' ')
		writeNum(outline[i+1])
	}
	if closed {
		d.WriteByte('L')
		writeNum(outline[len(outline)-2])
		d.WriteString(" 1000L")
		writeNum(outline[0])
		d.WriteString(" 1000Z")
	}
	return d.String()
}

func (l *linePicture) draw(ctx context.Context, s *stage) h.Node {
	plot := &h.ElRef{}
	v := visitOf(ctx)
	moves := func() bool { return v.moves(plot) }
	outline := func(t *rx.Track) []float64 { return l.outline(t, l.Line(t), l.stepped()) }
	var match func([]float64, int) []float64
	if l.Other != nil && !l.stepped() {
		match = resampled(1) // it is compared while a slider moves
	}
	line := v.travel(ctx, moves, outline, match)
	l.named = rx.NewMemo(ctx, l.naming).Get
	l.scaled = rx.NewMemo(ctx, l.scaleOf).Get
	if l.Drops != nil {
		l.falled = rx.NewMemoEqual(ctx, slices.Equal[[]fall], l.falls).Get
	}
	if l.Mark != nil {
		l.marked = rx.NewMemo(ctx, l.computeMarkPlaces).Get
	}
	parts := []h.Item{plotStyle.Sheet(), h.Data("plot", ""), inked(l.Ink), h.Ref(plot), paper(l.scale), l.belowKeep(ctx), l.todayRule()}
	ink := []h.Item{h.Group()}
	if l.Between && l.Other != nil {
		for _, above := range []bool{true, false} {
			gap := v.glide(ctx, moves, func(t *rx.Track) []float64 { return l.gap(t, above) })
			ink = append(ink, svgSheet(h.Path(gapStyle.Sheet(), h.Data("above", boolText(above)), h.BindAttr("d", func(t *rx.Track) string { return path(gap(t), false) }))))
		}
	} else {
		// The height of the wash reads as an amount, so there is none where the drawing does not begin at zero.
		ink = append(ink, h.If(func(t *rx.Track) bool { return l.scale(t).low == 0 }, func(ctx context.Context) h.Node { return washOf(ctx, line) }))
	}
	if l.Range != nil {
		band := v.glide(ctx, moves, l.rangeBand)
		ink = append(ink, svgSheet(h.Path(rangeStyle.Sheet(), h.Data("range", "likely"), h.BindAttr("d", func(t *rx.Track) string { return path(band(t), false) }))))
	}
	if l.Other != nil {
		other := v.glide(ctx, moves, l.otherWay)
		ink = append(ink, strokeOf(other, true))
	}
	if l.Expected != nil {
		expected := v.glide(ctx, moves, func(t *rx.Track) []float64 { return l.outline(t, goingOn(l.Line(t), l.Expected(t)), false) })
		ink = append(ink, svgSheet(h.Path(expectedStyle.Sheet(), h.Data("line", "expected"), h.BindAttr("d", func(t *rx.Track) string { return path(expected(t), false) }))))
	}
	if l.Past != nil {
		wake := v.glide(ctx, moves, l.wake)
		ink = append(ink, svgSheet(h.Path(wakeStyle.Sheet(), h.BindAttr("d", func(t *rx.Track) string { return path(wake(t), false) }))))
	}
	ink = append(ink, strokeOf(line, false))
	// Without a line to compare with, another number of days is another picture: it is drawn anew
	// instead of being bent.
	parts = append(parts, h.Div(inkStyle.Sheet(), opened(ctx, s.name+" ink", ink...)), ruleAmounts(ctx, l.scale, l.money, l.figures), l.drops(), l.names(ctx), l.mark(ctx, s), s.veil(l.spot), s.pointer(l.spot), s.reader())
	language := Tongue(ctx)
	return h.Div(h.Div(parts...), days(func(t *rx.Track) []dayLabel {
		language(t)
		return thinned(l.dayLabels(t, i18n.T(ctx, "web.picture.today")))
	}))
}

// money writes an amount of the axis.
func (l *linePicture) money(value float64, t *rx.Track) string {
	Tongue(l.words)(t)
	line := l.known(t)
	if len(line) == 0 {
		return ""
	}
	code := line[0].Amount.Currency
	amount := money.New(currency.MinorFromMajor(value, code), code)
	if l.Say != nil && amount.IsNegative() {
		return l.Say(amount, false)
	}
	return AmountText(amount)
}

// belowKeep shades what lies under the amount to keep.
func (l *linePicture) belowKeep(context.Context) h.Node {
	if l.Keep == nil {
		return h.Fragment()
	}
	return h.If(func(t *rx.Track) bool { s := l.scaleOf(t); k := l.keeping(t); return k > 0 && k > s.low && k < s.high }, func(context.Context) h.Node {
		return h.Div(layerStyle.Sheet(), across0(func(t *rx.Track) float64 { return l.scaleOf(t).down(l.keeping(t)) }), h.Aria("hidden", "true"),
			h.Div(keepStyle.Sheet(), h.Span(keepText.Sheet(), h.Text(l.keepWords))))
	})
}
