// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// FlowKind is what a FlowStep does, which decides its shape.
type FlowKind string

// The kinds.
const (
	FlowAction    FlowKind = ""          // something that is done
	FlowStart     FlowKind = "start"     // what sets the flow off
	FlowCondition FlowKind = "condition" // a check that must pass
)

// FlowStep is one step of a FlowSteps diagram.
type FlowStep struct {
	Kind  FlowKind
	Label kit.Text
	Link  kit.Text // text on the line leading into the step, such as "yes"
}

// FlowStepsOpts parameterises FlowSteps.
type FlowStepsOpts struct {
	kit.Common
	Label kit.Text // names the diagram
	Steps []FlowStep
}

var (
	flowList = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; align-items: center; margin: 0; padding: 0; list-style: none; font-family: var(--fw-font-body); font-size: var(--fw-text-md)"))
	}}
	flowRow = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-direction: column; align-items: center; max-width: 100%"))
	}}
	flowLine = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; align-items: center; min-height: var(--fw-space-lg); padding-inline-start: var(--fw-space-xs); border-inline-start: var(--fw-line-heavy); color: var(--fw-muted); font-size: var(--fw-text-sm)"))
	}}
	flowBox = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("box-sizing: border-box; max-width: 100%; padding: var(--fw-pad-inset-sm); overflow-wrap: anywhere; text-align: center; background: var(--fw-surface); color: var(--fw-fg); border: var(--fw-line-default); border-radius: var(--fw-radius-md)"),
			css.AttrSel(`[data-kind="start"]`, css.Decls("border-radius: var(--fw-radius-full); padding-inline: var(--fw-space-lg)")),
			css.AttrSel(`[data-kind="condition"]`, css.Decls("border: var(--fw-line-dashed); background: var(--fw-accent-tint)")))
	}}
)

// FlowSteps draws a flow that runs from top to bottom: what starts it, an optional
// check, and what happens then. It is an ordered list, so a screen reader reads the
// steps in order and a phone needs no sideways scrolling. It replaces the Mermaid
// flowchart of a workflow, and the Mermaid script with it.
//
// Stands in for monstercameron/GoWebFrameWidgets#188.
func FlowSteps(ctx context.Context, o FlowStepsOpts) h.Node {
	items := []h.Item{flowList.Sheet(), h.ID(o.ElementID(ctx, "flow")), o.Label.Attr(ctx, "aria-label")}
	for i, s := range o.Steps {
		row := []h.Item{flowRow.Sheet()}
		if i > 0 {
			row = append(row, h.Span(flowLine.Sheet(), s.Link.Node(ctx)))
		}
		row = append(row, h.Span(flowBox.Sheet(), h.Data("kind", string(s.Kind)), s.Label.Node(ctx)))
		items = append(items, h.Li(row...))
	}
	return h.Ol(append(items, o.Attrs...)...)
}
