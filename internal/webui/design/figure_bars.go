// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

const tickSize = "--fw-text-xs" // the letters along the axes of a chart

// letterStyle is one letter high, takes no room and is not seen.
var letterStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("position: absolute; visibility: hidden; pointer-events: none; width: 0; height: var(" + tickSize + ")"))
}}

// Bars is charts.Bar for a person who has made the letters larger: it leaves room for the amounts and
// names fewer of the bars. charts.Bar counts the letters of a label and takes them for the usual size,
// so each label gets characters that are not seen and take no room, as many as it has to count more
// (monstercameron/GoWebFrameWidgets#276).
func Bars(ctx context.Context, o charts.BarOpts) h.Node {
	usual := ds.Pixels(tickSize)
	letter := rx.New(usual)
	if labels := o.Labels; labels != nil {
		o.Labels = func(t *rx.Track) []kit.Text {
			larger := letter.Get(t) / usual
			out := make([]kit.Text, 0, len(labels(t)))
			for _, label := range labels(t) {
				out = append(out, kit.Fn(func(t *rx.Track) string { return roomFor(label.Getter(ctx)(t), larger, 0) }))
			}
			return out
		}
	}
	if format := o.FormatValue; format != nil {
		// The gap between an amount and its axis grows with the letters.
		o.FormatValue = func(value float64) string { return roomFor(format(value), letter.Peek()/usual, axisGap) }
	}
	return h.Fragment(h.Span(letterStyle.Sheet(), h.Aria("hidden", "true"), heightOf(letter)), charts.Bar(ctx, o))
}

// axisGap is the gap between an amount and its axis, in letters.
const axisGap = 2

// roomFor makes a text count for the room it takes in letters that are so many times larger, together
// with a gap of so many letters.
func roomFor(text string, larger float64, gap int) string {
	short := float64(utf8.RuneCountInString(text)+gap) * (larger - 1)
	more := int(short)
	if float64(more) < short {
		more++
	}
	return text + strings.Repeat("\u2060", max(0, more))
}
