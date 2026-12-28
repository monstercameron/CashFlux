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

var (
	inlineActionListStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("container-type: inline-size; margin: 0; padding: 0; list-style: none"))
	}}
	inlineActionRowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-2xs) var(--fw-space-md); padding-block: var(--fw-space-xs); border-block-start: var(--fw-line-subtle)"),
			css.AttrSel(`[data-first="true"]`, css.Decls("border-block-start: none")),
			css.Container("(min-width: 24rem)", css.Decls("grid-template-columns: minmax(0, 1fr) auto auto")),
		)
	}}
	inlineActionNameStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("min-width: 0; font-weight: var(--fw-weight-semibold); overflow-wrap: anywhere"))
	}}
	inlineActionAmtStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			append(toneRules(), css.Decls("font-weight: var(--fw-weight-medium); font-variant-numeric: tabular-nums lining-nums; white-space: nowrap; text-align: end"))...,
		)
	}}
	inlineActionBtnStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("grid-column: 1 / -1; justify-self: end; margin-inline-end: calc(-1 * var(--fw-space-sm))"),
			css.Container("(min-width: 24rem)", css.Decls("grid-column: auto")),
		)
	}}

	checkListStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; gap: var(--fw-space-xs); margin: 0; padding: 0; border: none"))
	}}
	checkLegendStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("padding: 0; margin-block-end: var(--fw-space-2xs); font-size: var(--fw-text-md); font-weight: var(--fw-weight-semibold); color: var(--fw-fg)"))
	}}
	checkRowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-xs) var(--fw-space-md)"))
	}}
	checkInfoStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("font-size: var(--fw-text-md); color: var(--fw-muted); font-variant-numeric: tabular-nums lining-nums; text-align: end; white-space: nowrap"),
			css.AttrSel(`[data-active="true"]`, css.Decls("color: var(--fw-fg-soft)")),
		)
	}}
	panelNoteTextStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; font-size: var(--fw-text-md); color: var(--fw-muted)"))
	}}

	panelSectionStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; gap: var(--fw-space-sm); border-block-start: var(--fw-line-subtle); padding-block-start: var(--fw-space-md)"))
	}}
	panelSectionHeadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: var(--fw-space-2xs) var(--fw-space-md)"))
	}}
	panelSectionNoteStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-size: var(--fw-text-md); color: var(--fw-muted)"))
	}}

	treeListStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; padding: 0; list-style: none"))
	}}
	treeRowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: var(--fw-space-sm); padding-block: var(--fw-space-xs); border-block-start: var(--fw-line-subtle)"),
			css.AttrSel(`[data-first="true"]`, css.Decls("border-block-start: none")),
		)
	}}
	treeNameStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(
			css.Decls("display: inline-flex; align-items: center; gap: var(--fw-space-xs); min-width: 0; overflow-wrap: anywhere"),
			css.AttrSel(`[data-child="true"]`, css.Decls("margin-inline-start: var(--fw-space-sm); padding-inline-start: var(--fw-space-sm); border-inline-start: var(--fw-line-default)")),
		)
	}}

	rowMetaStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; gap: var(--fw-space-2xs); min-width: 0"))
	}}
	inlineLinksStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-xs) var(--fw-space-md)"))
	}}
	fieldHintRowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; align-items: center; gap: var(--fw-space-2xs) var(--fw-space-sm); margin-block-start: calc(-1 * var(--fw-space-xs)); font-size: var(--fw-text-md); color: var(--fw-fg-soft)"))
	}}
	formGroupDividerStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("padding-block-start: var(--fw-space-sm); border-block-start: var(--fw-line-subtle)"))
	}}
)

// nameBeside marks a row that has a name and beside it a figure or a control. LargeTextRules puts them below
// each other, where there is no room for both.
var nameBeside = h.Data("name-beside", "")

// InlineActionList renders a compact list of rows that keep name, figure, and action on one line
// inside a drawer, wrapping the action tightly on phones.
func InlineActionList(ctx context.Context, label kit.Text, body h.Node) h.Node {
	return h.Ul(inlineActionListStyle.Sheet(), h.Role("list"), label.Attr(ctx, "aria-label"), body)
}

// InlineActionRow renders one row of InlineActionList.
func InlineActionRow(_ context.Context, first rx.Getter[bool], name rx.Getter[string], figure rx.Getter[string], tone Tone, action h.Node) h.Node {
	return h.Li(inlineActionRowStyle.Sheet(), nameBeside, h.BindAttr("data-first", func(t *rx.Track) string { return strconv.FormatBool(first(t)) }),
		h.Span(inlineActionNameStyle.Sheet(), h.Text(name)),
		h.Span(inlineActionAmtStyle.Sheet(), h.Attr("data-tone", string(tone)), h.Text(figure)),
		h.Div(inlineActionBtnStyle.Sheet(), action),
	)
}

// CheckList wraps a fieldset of CheckRow entries.
func CheckList(ctx context.Context, label kit.Text, items ...h.Item) h.Node {
	all := append([]h.Item{checkListStyle.Sheet(), h.Legend(checkLegendStyle.Sheet(), label.Node(ctx))}, items...)
	return h.Fieldset(all...)
}

// CheckRow places a checkbox on the left and a live figure note on the right.
func CheckRow(_ context.Context, control h.Node, info rx.Getter[string], active rx.Getter[bool]) h.Node {
	return h.Div(checkRowStyle.Sheet(), nameBeside, control,
		h.Span(checkInfoStyle.Sheet(), h.BindAttr("data-active", func(t *rx.Track) string { return strconv.FormatBool(active(t)) }), h.Text(info)),
	)
}

// QuietNote renders a short muted explanatory line inside a drawer panel.
func QuietNote(ctx context.Context, text kit.Text) h.Node {
	return h.P(panelNoteTextStyle.Sheet(), text.Node(ctx))
}

// PanelSection renders a separated section inside a drawer panel with optional quiet note beside its title.
func PanelSection(ctx context.Context, title, note kit.Text, body ...h.Item) h.Node {
	var head h.Node = SectionTitle(ctx, title)
	if !note.Zero() {
		head = h.Div(panelSectionHeadStyle.Sheet(), head, h.Span(panelSectionNoteStyle.Sheet(), note.Node(ctx)))
	}
	return h.Section(append([]h.Item{panelSectionStyle.Sheet(), head}, body...)...)
}

// TreeSelectList renders a frameless list of category rows with optional indentation and trailing controls.
func TreeSelectList(ctx context.Context, label kit.Text, body h.Node) h.Node {
	return h.Ul(treeListStyle.Sheet(), h.Role("list"), label.Attr(ctx, "aria-label"), body)
}

// TreeSelectRow renders one row of TreeSelectList with glyph, optional child indentation, and trailing control.
func TreeSelectRow(ctx context.Context, first rx.Getter[bool], child bool, icon, name string, control h.Node) h.Node {
	return h.Li(treeRowStyle.Sheet(), nameBeside, h.BindAttr("data-first", func(t *rx.Track) string { return strconv.FormatBool(first(t)) }),
		h.Span(treeNameStyle.Sheet(), h.Data("child", strconv.FormatBool(child)),
			CategorySign(ctx, icon),
			h.Span(h.T(name))),
		control,
	)
}

// RowMeta stacks a row title and quiet secondary lines cleanly inside an inline amount row.
func RowMeta(_ context.Context, items ...h.Item) h.Node {
	return h.Div(append([]h.Item{rowMetaStyle.Sheet()}, items...)...)
}

// InlineLinks lays out quiet text links flush left in a wrapping row.
func InlineLinks(_ context.Context, items ...h.Item) h.Node {
	return h.Div(append([]h.Item{inlineLinksStyle.Sheet()}, items...)...)
}

// FieldHintRow places a live explanatory sentence and optional quick action directly below a form field.
func FieldHintRow(_ context.Context, items ...h.Item) h.Node {
	return h.Div(append([]h.Item{fieldHintRowStyle.Sheet(), h.Aria("live", "polite")}, items...)...)
}

// FormGroupHead renders a form group divider and optional heading inside a Fold.
func FormGroupHead(ctx context.Context, title kit.Text, withDivider bool) h.Node {
	var items []h.Item
	if withDivider {
		items = append(items, formGroupDividerStyle.Sheet())
	}
	if !title.Zero() {
		items = append(items, SectionTitle(ctx, title))
	}
	return h.Div(items...)
}
