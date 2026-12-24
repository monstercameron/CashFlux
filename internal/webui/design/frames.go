// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// besideRail matches windows where the list of pages is always there. Contents may then take two
// columns.
var besideRail = "(min-width: " + ds.Value("--fw-bp-split") + ")"

var (
	// besideFrameStyle lets Beside decide by its own width (in rem), so large text stacks instead of
	// squeezing the main column beside a wide aside.
	besideFrameStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("container-type: inline-size; min-width: 0"))
	}}
	besideStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); align-items: start; gap: var(--fw-space-lg)"),
			css.Container("(min-width: 44rem)", css.Decls("grid-template-columns: minmax(0, 1fr) clamp(20rem, 36%, 27rem)")),
			css.AttrSel(`[data-alone="true"]`, css.Container("(min-width: 44rem)", css.Decls("grid-template-columns: minmax(0, 1fr)"))))
	}}
	// A calendar fills its column, so that its days line up with what stands above and below.
	columnStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-lg); min-width: 0; --fw-size-calendar: 100%"))
	}}
)

// OpeningPart draws an Opening in the body of a page whose views each have an answer of their own.
// Such a page leaves out PageOpts.Opening.
func OpeningPart(ctx context.Context, get rx.Getter[*Opening]) h.Node { return opening(ctx, get) }

var topicLeadStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: flex-start; justify-content: space-between; gap: var(--fw-space-md)"),
		// Without an answer the action stands at the end of the title's line, as in the head of a page.
		css.AttrSel(`[data-alone="true"]`, css.Media(roomyHead, css.Decls("justify-content: flex-end; margin-block-start: calc(-1 * var(--fw-space-lg) - var(--fw-control-icon))"))))
}}

// TopicLead is the start of a topic: its answer, and at the end of that line the one main action. Either
// may be nil. The action is shown while when is true, or always without it.
func TopicLead(ctx context.Context, get rx.Getter[*Opening], main *widgets.Action, when rx.Getter[bool]) h.Node {
	if get == nil && main == nil {
		return h.Fragment()
	}
	items := []h.Item{topicLeadStyle.Sheet(), h.Data("actions", ""), h.BindAttr("data-alone", func(t *rx.Track) string { return strconv.FormatBool(get == nil || get(t) == nil) })}
	if get != nil {
		items = append(items, opening(ctx, get))
	}
	if main != nil {
		button := func(ctx context.Context) h.Node { return mainButton(ctx, *main) }
		if when != nil {
			items = append(items, h.If(when, button))
		} else {
			items = append(items, button(ctx))
		}
	}
	return h.Div(items...)
}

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

// Stacked puts the parts of a page under one another, with the distance all of them have.
// In the browser it mounts the first part immediately and yields between following parts so opening
// stays responsive without shifting what is already on screen.
func Stacked(ctx context.Context, parts ...func(context.Context) h.Node) h.Node {
	if len(parts) <= 1 {
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: parts})
	}
	return stackedWith(ctx, NewStage(ctx, StageOptions{Initial: 1}), parts...)
}

func stackedWith(ctx context.Context, stage *Stage, parts ...func(context.Context) h.Node) h.Node {
	if stage == nil || !stage.Enabled() || len(parts) <= 1 {
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: parts})
	}
	staged := make([]func(context.Context) h.Node, len(parts))
	staged[0] = parts[0]
	for i := 1; i < len(parts); i++ {
		part := parts[i]
		idx := i
		staged[i] = func(ctx context.Context) h.Node { return stage.Wrap(ctx, idx, 0, part) }
	}
	return h.Fragment(stage.Listeners(), widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: staged}))
}

// Pair puts two parts of the same weight next to each other where there is room, such as what came in and
// what went out. For a part and something about it use Beside.
func Pair(ctx context.Context, parts ...func(context.Context) h.Node) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Grid: true, Gap: widgets.GapLG, Responsive: widgets.ResponsiveColumns{Base: 1, MD: 1, LG: 2}, Items: parts})
}

// Beside puts aside next to main where the list of pages is always there, and below it in narrower
// windows. Each may hold several panels, one under the other: return them as an h.Fragment. A LinePicture
// or BandsPicture that is alone in its column grows with the other one.
func Beside(ctx context.Context, main, aside func(context.Context) h.Node) h.Node {
	return besideWith(ctx, NewStage(ctx, StageOptions{Initial: 1}), main, aside)
}

func besideWith(ctx context.Context, stage *Stage, main, aside func(context.Context) h.Node) h.Node {
	second := aside
	listeners := h.Group()
	if stage != nil && stage.Enabled() {
		listeners = stage.Listeners()
		second = func(ctx context.Context) h.Node { return stage.Wrap(ctx, 1, 0, aside) }
	}
	return h.Div(besideFrameStyle.Sheet(), listeners, h.Div(besideStyle.Sheet(), h.Div(columnStyle.Sheet(), h.Data("column", ""), main(ctx)), h.Div(columnStyle.Sheet(), h.Data("column", ""), second(ctx))))
}

// BesideWhen renders main permanently in place and shows aside beside it only while show is true,
// avoiding tearing down and remounting main when optional side content arrives asynchronously.
func BesideWhen(ctx context.Context, main, aside func(context.Context) h.Node, show rx.Getter[bool]) h.Node {
	alone := func(t *rx.Track) string { return strconv.FormatBool(!show(t)) }
	return h.Div(besideFrameStyle.Sheet(), h.Div(besideStyle.Sheet(), h.BindAttr("data-alone", alone),
		h.Div(columnStyle.Sheet(), h.Data("column", ""), main(ctx)),
		h.If(show, func(ctx context.Context) h.Node {
			return h.Div(columnStyle.Sheet(), h.Data("column", ""), aside(ctx))
		}),
	))
}

// WideSplit reports whether the viewport is wide enough to show the page rail beside the page.
func WideSplit(ctx context.Context) rx.Getter[bool] {
	return observers.MatchMedia(ctx, besideRail)
}

// BesideAsideFirst puts aside next to main where the list of pages is always there, and places aside
// before main in narrower windows so reading and tab order both match the screen.
func BesideAsideFirst(ctx context.Context, main, aside func(context.Context) h.Node) h.Node {
	return BesideAsideFirstWith(ctx, WideSplit(ctx), main, aside)
}

// BesideAsideFirstWith is BesideAsideFirst using a caller-owned WideSplit getter created at page top.
func BesideAsideFirstWith(ctx context.Context, wide rx.Getter[bool], main, aside func(context.Context) h.Node) h.Node {
	return h.IfElse(wide,
		func(ctx context.Context) h.Node { return Beside(ctx, main, aside) },
		func(ctx context.Context) h.Node { return Stacked(ctx, aside, main) })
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
