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

// GlyphOption is one choice in GlyphGrid.
type GlyphOption struct {
	Name  string
	Label string
}

var (
	glyphFieldStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; padding: 0; border: 0; min-width: 0; display: grid; gap: var(--fw-space-xs)"))
	}}
	glyphLegendStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("padding: 0; font-size: var(--fw-text-md); font-weight: var(--fw-weight-medium); color: var(--fw-fg)"))
	}}
	glyphHelpStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; font-size: var(--fw-text-sm); color: var(--fw-muted)"))
	}}
	glyphGridStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: repeat(auto-fill, minmax(var(--fw-touch-target), 1fr)); gap: var(--fw-space-xs)"))
	}}
	glyphCellStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-inline-size: var(--fw-touch-target); min-block-size: var(--fw-touch-target); padding: 0; border-radius: var(--fw-radius-sm)"),
			css.AttrSel(`[aria-pressed="true"]`, css.Decls("background: var(--fw-accent-tint); border-color: var(--fw-blue); color: var(--fw-fg)")))
	}}
	glyphProposalStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; gap: var(--fw-space-xs); padding: var(--fw-space-2xs) var(--fw-space-xs); border: var(--fw-border-width) solid var(--fw-border); border-radius: var(--fw-radius-sm); background: var(--fw-surface)"))
	}}
)

// GlyphGridOpts configures GlyphGrid.
type GlyphGridOpts struct {
	Label   kit.Text
	Help    kit.Text
	Options []GlyphOption
	Value   rx.Getter[string]
	Choose  func(name string)
	// Actions renders optional buttons (such as "Choose automatically" and "Suggest with Smart+")
	// between the legend and the grid of glyphs.
	Actions func(context.Context) h.Node
}

// GlyphGrid renders a keyboard- and touch-accessible grid of category glyphs. Each button is at
// least var(--fw-touch-target) square, carries an accessible name, and marks the active glyph.
func GlyphGrid(ctx context.Context, o GlyphGridOpts) h.Node {
	items := make([]h.Item, 0, len(o.Options)+3)
	items = append(items, glyphGridStyle.Sheet(), h.Role("group"), o.Label.Attr(ctx, "aria-label"))
	for _, opt := range o.Options {
		chosen := opt
		items = append(items, kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{
				AriaLabel: kit.Lit(chosen.Label),
				Attrs:     []h.Item{glyphCellStyle.Sheet(), h.Attr("title", chosen.Label), h.Data("glyph-choice", chosen.Name)},
			},
			IconOnly: true,
			Variant:  kit.Outline,
			Pressed:  func(t *rx.Track) bool { return o.Value(t) == chosen.Name },
			Leading:  func(ctx context.Context) h.Node { return CategorySign(ctx, chosen.Name) },
			OnClick:  func() { o.Choose(chosen.Name) },
		}))
	}
	parts := []h.Item{glyphFieldStyle.Sheet(), h.Legend(glyphLegendStyle.Sheet(), o.Label.Node(ctx))}
	if !o.Help.Zero() {
		parts = append(parts, h.P(glyphHelpStyle.Sheet(), o.Help.Node(ctx)))
	}
	if o.Actions != nil {
		parts = append(parts, o.Actions(ctx))
	}
	parts = append(parts, h.Div(items...))
	return h.Fieldset(parts...)
}

// GlyphProposalBadge renders the old and proposed glyphs side by side, marked with the Smart+ plus
// on its border just like design.Smart.
func GlyphProposalBadge(ctx context.Context, oldName, newName string) h.Node {
	return h.Span(glyphProposalStyle.Sheet(), smartStyle.Sheet(),
		kit.Msg("web.smart").Attr(ctx, "title"), h.Data("smart", "true"),
		CategorySign(ctx, oldName),
		h.Span(h.Aria("hidden", "true"), h.T("→")),
		CategorySign(ctx, newName))
}
