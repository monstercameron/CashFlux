// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
)

// besideRail matches windows where the list of pages is always there. Contents may then take two
// columns.
var besideRail = "(min-width: " + ds.Value("--fw-bp-split") + ")"

var (
	besideStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); align-items: start; gap: var(--fw-space-lg)"),
			css.Media(besideRail, css.Decls("grid-template-columns: minmax(0, 3fr) minmax(0, 2fr)")))
	}}
	columnStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg); min-width: 0"))
	}}
)

// OpeningPart draws an Opening in the body of a page whose views each have an answer of their own.
// Such a page leaves out PageOpts.Opening.
func OpeningPart(ctx context.Context, get rx.Getter[*Opening]) h.Node { return opening(ctx, get) }

// fillRules let a picture that is alone in a column of Beside grow until both columns end together. It
// never gets lower than it is by itself. plotStyle has the height it starts from.
func fillRules() []css.GlobalRule {
	const (
		alone = `[data-column] > [data-showpiece]:only-child`
		grows = "display: flex; flex-direction: column"
	)
	return []css.GlobalRule{
		css.GlobalMedia(css.LayerWhen, besideRail, `[data-column]:has(> [data-showpiece]:only-child [data-plot])`, css.Decls("align-self: stretch")),
		css.GlobalMedia(css.LayerWhen, besideRail, alone+`:has([data-plot])`, css.Decls(grows)),
		css.GlobalMedia(css.LayerWhen, besideRail, alone+` :has([data-plot])`, css.Decls(grows+"; flex: 1 1 auto")),
		css.GlobalMedia(css.LayerWhen, besideRail, alone+` [data-plot]`, css.Decls("flex: 1 0 "+plotHeight+"; block-size: auto; max-block-size: 30rem")),
	}
}

// Beside puts aside next to main where the list of pages is always there, and below it in narrower
// windows. Each may hold several panels, one under the other: return them as an h.Fragment. A LinePicture
// or BandsPicture that is alone in its column grows with the other one.
func Beside(ctx context.Context, main, aside func(context.Context) h.Node) h.Node {
	return h.Div(besideStyle.Sheet(), h.Div(columnStyle.Sheet(), h.Data("column", ""), main(ctx)), h.Div(columnStyle.Sheet(), h.Data("column", ""), aside(ctx)))
}

// leadToStep moves the focus to the answer when a page of several steps shows another one, and to
// the title when the step has no answer. Without it the focus would be lost with the button that
// was pressed. The first step that is known is where the page starts, and moves nothing.
func leadToStep(ctx context.Context, step rx.Getter[string]) h.Item {
	page := &h.ElRef{}
	shown := step(rx.Untracked())
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := step(t)
		if now == shown {
			return
		}
		from := shown
		shown = now
		if from == "" {
			return
		}
		rx.AfterCommit(ctx, func() {
			for _, part := range []string{"[data-answer]", "h1"} {
				if to := page.Find(part); to.IsConnected() {
					to.Focus()
					to.ScrollIntoView(h.ScrollOpts{Block: "nearest"})
					return
				}
			}
		})
	})
	return h.Ref(page)
}
