// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// WhatIfOpts parameterises WhatIf.
type WhatIfOpts struct {
	ID string
	// Label is the question: "More each month".
	Label kit.Text
	// Value is where the slider stands, from 0 to Stops-1. The picture follows it while it is
	// dragged, so the page has worked out every stop beforehand.
	Value *rx.Signal[float64]
	Stops int
	// Marks name stops above the slider: "Today", "Good". Their Value is counted like Value.
	Marks []kit.SliderMark
	// Format writes a stop: "$150.00". It is written again when what it is made of changes.
	Format func(t *rx.Track, stop int) string
	// Says is what this stop comes to, in one sentence: "Debt free in March 2029, and $1,204.00
	// less interest."
	Says rx.Getter[[]Sentence]
	// Settled is called when the slider is let go, or a key moved it, for the address.
	Settled func(stop int)
}

var (
	whatIfStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: var(--what-if, grid); grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs) var(--fw-space-lg); align-items: center"),
			css.Container("(min-width: 44rem)", css.Decls("grid-template-columns: minmax(0, 2fr) minmax(0, 3fr)")))
	}}
	// In a triesStyle the sentence and the slider are cells of that.
	triesStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("--what-if: contents; display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-sm) var(--fw-space-lg); align-items: end"),
			css.Container("(min-width: 44rem)", css.Decls("--what-if-says: 0; --what-if-slider: 1 / -1; --what-if-slider-order: 2; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr)")))
	}}
	whatIfSlider = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("order: var(--what-if-slider-order, 0); grid-column: var(--what-if-slider, auto); min-width: 0"))
	}}
	// The sentence stands behind the slider in DOM and visually on a phone: a longer one above it would
	// push the slider away from under the finger. It has room for three lines there, and for two on a wide
	// sheet, so that what follows does not move either.
	whatIfSays = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("order: var(--what-if-says, 0); min-height: 4.5em; margin: 0; text-wrap: pretty"),
			css.Container("(min-width: 44rem)", css.Decls("min-height: 3em; align-content: center")))
	}}
)

// WhatIf is a slider to try something out with, and the sentence that says what it comes to. It is
// the Control of a Showpiece, whose drawing follows the slider. Nothing is saved.
func WhatIf(ctx context.Context, o WhatIfOpts) h.Node {
	language := Tongue(ctx)
	heard := rx.New("")
	first := true
	lastLocale, lastText := "", ""
	rx.WatchSync(ctx, func(t *rx.Track) {
		loc := language(t)
		text := spoken(ctx, o.Says(t))
		if first {
			first = false
			lastLocale, lastText = loc, text
			return
		}
		if loc != lastLocale {
			lastLocale, lastText = loc, text
			if heard.Peek() != "" {
				heard.Set(text)
			}
			return
		}
		if text == lastText {
			return
		}
		lastText = text
		heard.Set(text)
	})
	at := o.stands(ctx)
	return h.Div(whatIfStyle.Sheet(),
		h.Div(whatIfSlider.Sheet(), h.Key(language, func(ctx context.Context, _ string) h.Node {
			return kit.Slider(ctx, kit.SliderOpts{
				Common: kit.Common{ID: o.ID}, Label: o.Label, Value: at, Max: float64(max(o.Stops-1, 1)), Step: 1, Marks: o.Marks,
				Format: func(v float64) string { return o.Format(rx.Untracked(), o.stop(v)) },
				OnChange: func(v float64) {
					heard.Set(spoken(ctx, o.Says(rx.Untracked())))
					if o.Settled != nil {
						o.Settled(int(v))
					}
				},
			})
		})),
		h.Div(whatIfSays.Sheet(), h.Key(func(t *rx.Track) string { return language(t) + spoken(ctx, o.Says(t)) }, func(ctx context.Context, _ string) h.Node {
			var parts []h.Item
			for _, s := range o.Says(rx.Untracked()) {
				parts = append(parts, s.Nodes(ctx), h.T(" "))
			}
			return h.Fragment(parts...)
		})),
		// While it is dragged only the slider speaks. The sentence is read out when it rests.
		h.Span(ds.SrOnly, h.Aria("live", "polite"), h.Text(heard.Get)))
}

func (o WhatIfOpts) stop(value float64) int { return min(max(int(value), 0), o.Stops-1) }

// stands is Value for the slider, which writes a stop only when it moves. This one also moves, to where it
// stands, when the words for the stop have changed.
func (o WhatIfOpts) stands(ctx context.Context) *rx.Signal[float64] {
	at := rx.NewEqual(o.Value.Peek(), nil)
	last := o.Format(rx.Untracked(), o.stop(at.Peek()))
	rx.WatchSync(ctx, func(t *rx.Track) {
		value := o.Value.Get(t)
		text := o.Format(t, o.stop(value))
		if value != at.Peek() || text != last {
			last = text
			at.Set(value)
		}
	})
	rx.WatchSync(ctx, func(t *rx.Track) { o.Value.Set(at.Get(t)) })
	return at
}

// Tries is a choice of what to try out, such as which debt, with the WhatIf for it. On a wide sheet the
// choice and the sentence stand side by side, and the slider has the whole width below them. try may
// draw a line of text instead, when there is nothing to try.
func Tries(ctx context.Context, choice, try func(context.Context) h.Node) h.Node {
	return h.Div(triesStyle.Sheet(), h.Div(choice(ctx)), try(ctx))
}

func spoken(ctx context.Context, sentences []Sentence) string {
	text := ""
	for i, s := range sentences {
		if i > 0 {
			text += " "
		}
		text += s.String(ctx)
	}
	return text
}
