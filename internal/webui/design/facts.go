// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// FactItem is one term and its value in Facts.
type FactItem struct {
	Term kit.Text
	// Value is plain text on the right, optionally with Sign and Href.
	Value string
	// Sign is the glyph of a category before Value. See CategorySign.
	Sign string
	// Href makes Value a link.
	Href string
	// Values lists several values on the right when Value is empty, each with its own optional glyph
	// or link (for example, the categories a budget counts).
	Values []FactValue
}

// FactValue is one entry of a FactItem with several values.
type FactValue struct {
	Text string
	Sign string
	Href string
}

// Facts lists term-value pairs in a <dl> with the height, line and spacing of Rows(Plain). Terms
// sit on the left and values wrap at the right edge; a value can be a link and carry a category glyph.
func Facts(ctx context.Context, items []FactItem) h.Node {
	if len(items) == 0 {
		return h.Fragment()
	}
	pairs := make([]h.Item, 0, len(items)+1)
	pairs = append(pairs, factsListStyle.Sheet())
	for i, item := range items {
		pairs = append(pairs, h.Div(
			factPairStyle.Sheet(),
			h.Data("first", strconv.FormatBool(i == 0)),
			h.Dt(factTermStyle.Sheet(), item.Term.Node(ctx)),
			h.Dd(factValueStyle.Sheet(), factValues(ctx, item)),
		))
	}
	return h.Dl(pairs...)
}

func factValues(ctx context.Context, item FactItem) h.Node {
	if len(item.Values) > 0 {
		nodes := make([]h.Item, 0, len(item.Values))
		for _, v := range item.Values {
			nodes = append(nodes, factEntry(ctx, v))
		}
		return h.Fragment(nodes...)
	}
	return factEntry(ctx, FactValue{Text: item.Value, Sign: item.Sign, Href: item.Href})
}

func factEntry(ctx context.Context, v FactValue) h.Node {
	if v.Href != "" {
		return link(ctx, rx.Const(v.Href), factLinkStyle.Sheet(), factEntryBody(ctx, v))
	}
	return h.Span(factEntryStyle.Sheet(), factEntryBody(ctx, v))
}

func factEntryBody(ctx context.Context, v FactValue) h.Node {
	return h.Fragment(signBefore(ctx, rx.Const(v.Sign)), h.T(v.Text))
}

var (
	// Matches listStyle for Plain rows so the last item does not push the section divider down.
	factsListStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; margin-block-end: calc(-1 * var(--fw-space-sm)); font-size: var(--fw-text-base); line-height: var(--fw-leading-normal); color: var(--fw-fg)"))
	}}
	// Matches rowStyle spacing and hairline divider above every row except the first.
	factPairStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: flex; flex-wrap: wrap; justify-content: space-between; align-items: baseline; gap: var(--fw-space-2xs) var(--fw-space-md); min-width: 0; padding-block: var(--fw-space-sm); border-block-start: var(--fw-line-subtle)"),
			css.AttrSel(`[data-first="true"]`, css.Decls("border-block-start: none")),
		)
	}}
	factTermStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("flex: 0 0 auto; max-width: 100%; font-size: var(--fw-text-md); color: var(--fw-muted); overflow-wrap: anywhere"))
	}}
	factValueStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; margin-inline-start: auto; flex: 1 1 auto; min-width: 0; display: flex; flex-wrap: wrap; justify-content: flex-end; align-items: baseline; gap: var(--fw-space-2xs) var(--fw-space-md); text-align: end; font-weight: var(--fw-weight-medium); font-variant-numeric: tabular-nums lining-nums; overflow-wrap: anywhere"))
	}}
	factEntryStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0; overflow-wrap: anywhere"))
	}}
	factLinkStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("min-width: 0; border-radius: var(--fw-radius-sm); color: inherit; text-decoration: underline; text-decoration-color: var(--fw-border-strong); text-underline-offset: var(--fw-size-underline-offset); overflow-wrap: anywhere"),
			css.Media("(hover: hover)", css.Hover(css.Decls("color: var(--fw-blue); text-decoration-color: currentColor"))),
			ds.FocusRing,
		)
	}}
)
