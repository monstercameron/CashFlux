// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"
	"unicode"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// Counting shows a figure that rolls into place like the wheels of a numbering stamp: once when the
// page is opened, and from the old figure to the new one when it changes. The real text is there
// from the first frame, for a screen reader and for copying; the wheels only cover it. name tells
// the figures of a page apart.
func Counting(_ context.Context, name string, text rx.Getter[string]) h.Node {
	return h.Key(text, func(ctx context.Context, now string) h.Node { return rolling(ctx, name, now) })
}

var (
	rollStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: inline-block; white-space: nowrap"))
	}}
	rollText = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.AttrSel(`[data-covered="true"]`, css.Decls("opacity: 0")))
	}}
	wheelsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset: 0; white-space: pre; pointer-events: none; user-select: none"))
	}}
	wheelStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: relative; display: inline-block; clip-path: inset(0)"))
	}}
	wheelRoom = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("visibility: hidden")) }}
	wheelRim  = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("position: absolute; inset-block-start: 0; inset-inline: 0; display: grid; justify-items: center"))
	}}
)

// rolling draws one figure. Nothing covers it when it has nowhere to roll from.
func rolling(ctx context.Context, name, text string) h.Node {
	v := visitOf(ctx)
	before, moves := v.since(name, text)
	wheels := wheelsOf(before, text)
	if !moves || !turns(wheels) {
		return h.T(text)
	}
	covered := rx.New(false)
	return h.Span(rollStyle.Sheet(),
		h.OnMount(func(_ context.Context, el *h.ElRef) { covered.Set(v.moves(el)) }),
		h.Span(rollText.Sheet(), h.BindAttr("data-covered", func(t *rx.Track) string { return boolText(covered.Get(t)) }), h.T(text)),
		h.If(covered.Get, func(context.Context) h.Node {
			items := []h.Item{wheelsStyle.Sheet(), h.Aria("hidden", "true"), h.OnMount(func(ctx context.Context, _ *h.ElRef) {
				rx.After(ctx, countTime, func() { covered.Set(false) })
			})}
			for _, w := range wheels {
				items = append(items, w.node())
			}
			return h.Span(items...)
		}))
}

// counts reports whether a text is a figure to count to. "March 2029" and names are not.
func counts(text string) bool {
	letters := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters <= 3 && digitsOf(text) != ""
}

func boolText(on bool) string {
	if on {
		return "true"
	}
	return "false"
}

// wheel is one place of a figure. rim holds the digits it passes, the last one being the one that
// stays; a sign or a comma has none.
type wheel struct {
	text string
	rim  []byte
	down bool // the figure falls, so the wheel turns backwards
}

func turns(wheels []wheel) bool {
	for _, w := range wheels {
		if len(w.rim) > 1 {
			return true
		}
	}
	return false
}

// wheelsOf works out how each digit gets from one figure to another. Places are counted from the
// right, as people do. A figure without a past counts up from nothing, and its last places turn
// once more than they need to, as on a counter.
func wheelsOf(before, now string) []wheel {
	from := digitsOf(before)
	to := digitsOf(now)
	down := before != "" && (len(to) < len(from) || len(to) == len(from) && to < from)
	var out []wheel
	place := 0
	for _, r := range now {
		if r < '0' || r > '9' {
			out = append(out, wheel{text: string(r)})
			continue
		}
		was := byte('0')
		if i := place + len(from) - len(to); i >= 0 && i < len(from) {
			was = from[i]
		}
		w := wheel{text: string(r), down: down}
		steps := (int(r) - int(was) + 10) % 10
		if down {
			steps = (10 - steps) % 10
		}
		if before == "" && place > 1 {
			steps += 10
		}
		for i := range steps + 1 {
			if down {
				i = -i
			}
			w.rim = append(w.rim, '0'+byte((int(was-'0')+i+10)%10)) // #nosec G115 -- a digit from 0 to 9
		}
		out = append(out, w)
		place++
	}
	return out
}

func digitsOf(text string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, text)
}

// node draws a wheel. Going up, the next digit comes from below.
func (w wheel) node() h.Node {
	if len(w.rim) < 2 {
		return h.T(w.text)
	}
	rim := []h.Item{wheelRim.Sheet()}
	for i := range w.rim {
		if w.down {
			i = len(w.rim) - 1 - i
		}
		rim = append(rim, h.Span(h.T(string(rune(w.rim[i])))))
	}
	away := "0 -" + percent(float64(len(w.rim)-1)/float64(len(w.rim)))
	first, last := "0 0", away
	if w.down {
		first, last = last, first
	}
	rim = append(rim, h.OnMount(func(ctx context.Context, el *h.ElRef) {
		// It stays at its end until the real text is uncovered.
		handle := graphics.Animate(el, []graphics.Keyframe{{"translate": first}, {"translate": last}},
			graphics.AnimOptions{Duration: countTime, Easing: easeOut, Fill: "both"})
		rx.OnCleanup(ctx, handle.Cancel)
	}))
	return h.Span(wheelStyle.Sheet(), h.Span(wheelRoom.Sheet(), h.T(w.text)), h.Span(rim...))
}
