// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"reflect"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/money"
)

// AmountRow is one line of AmountRows.
type AmountRow struct {
	ID, Title, Detail string
	// Note says what the amount leads to: "Reached by March".
	Note     string
	NoteTone Tone
	Currency string
	Amount   *money.Money // nil is an empty field
	// Worked marks an amount that follows from the others: it is there to read, not to change.
	Worked bool
	// Tag is an optional short button label shown in the row (for example "Need" or "Want");
	// clicking it calls AmountRowsOpts.OnTag(row.ID). TagLabel overrides the accessible label.
	Tag, TagLabel string
}

// AmountRowsOpts parameterises AmountRows.
type AmountRowsOpts struct {
	// Label names the list.
	Label kit.Text
	// Header and AmountHeader are optional short column headings shown above the list.
	Header, AmountHeader kit.Text
	// Field names the amount of a row, for those who hear it: "Amount for the holiday".
	Field func(AmountRow) kit.Text
	Rows  rx.Getter[[]AmountRow]
	// OnChange gets an amount as it is typed, or nil. What cannot be read is not passed on; the
	// field says why.
	OnChange func(id string, amount *money.Money)
	// OnTag is called when a row's Tag button is pressed.
	OnTag func(id string)
}

var (
	amountRowsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; padding: 0; list-style: none"))
	}}
	amountHeadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) minmax(7rem, 9.5rem); gap: var(--fw-space-md); padding-block-end: var(--fw-space-xs); border-block-end: var(--fw-line-subtle); font-size: var(--fw-text-md); font-weight: var(--fw-weight-semibold); color: var(--fw-muted)"))
	}}
	amountHeadEndStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("text-align: end"))
	}}
	amountRowStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) minmax(7rem, 9.5rem); align-items: start; gap: var(--fw-space-2xs) var(--fw-space-md); padding-block: var(--fw-space-xs); border-block-end: var(--fw-line-subtle)"))
	}}
	workedStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; text-align: end; font-weight: var(--fw-weight-semibold); font-variant-numeric: tabular-nums"))
	}}
	amountRowHeadStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; align-items: center; flex-wrap: wrap; gap: var(--fw-space-xs)"))
	}}
	amountRowNoteStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; color: var(--fw-muted)"),
			css.AttrSel(`[data-tone="good"]`, css.Decls("color: var(--fw-emerald)")),
			css.AttrSel(`[data-tone="watch"]`, css.Decls("color: var(--fw-amber)")),
			css.AttrSel(`[data-tone="bad"]`, css.Decls("color: var(--fw-signal)")))
	}}
)

// AmountRows is a list in which every line has an amount to change, such as what goes to each goal.
// The page keeps the amounts and answers with new notes.
func AmountRows(ctx context.Context, o AmountRowsOpts) h.Node {
	list := h.Ul(amountRowsStyle.Sheet(), h.Role("list"), o.Label.Attr(ctx, "aria-label"),
		h.ForSlice(o.Rows, func(r AmountRow) string { return r.ID }, func(a, b AmountRow) bool { return reflect.DeepEqual(a, b) },
			func(ctx context.Context, row rx.Read[AmountRow], _ rx.Read[int]) h.Node {
				return amountRow(ctx, o, row)
			}))
	if o.Header.Zero() && o.AmountHeader.Zero() {
		return list
	}
	return h.Div(AmountHead(ctx, o.Header, o.AmountHeader), list)
}

func amountRow(ctx context.Context, o AmountRowsOpts, row rx.Read[AmountRow]) h.Node {
	model := validate.NewTypedFormEqual(ctx, row.Peek(), func(a, b AmountRow) bool { return reflect.DeepEqual(a, b) })
	rx.WatchSync(ctx, func(t *rx.Track) {
		if now := row.Get(t); !reflect.DeepEqual(now, model.Peek()) {
			model.Store().Set(now)
		}
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		if typed := model.Value(t); !sameAmount(typed.Amount, row.Peek().Amount) {
			o.OnChange(typed.ID, typed.Amount)
		}
	})
	written := amounts(model, func(r AmountRow) string { return r.Currency })
	written.unseen = true
	field := numberInput(model, widgets.Field{Name: "amount", Label: o.Field(row.Peek())},
		func(r AmountRow) *money.Money { return r.Amount }, func(r *AmountRow, m *money.Money) { r.Amount = m }, written)
	line := func(style h.Item, text func(AmountRow) string) h.Node {
		return h.If(func(t *rx.Track) bool { return text(row.Get(t)) != "" }, func(context.Context) h.Node {
			return h.P(style, h.BindAttr("data-tone", func(t *rx.Track) string { return string(row.Get(t).NoteTone) }),
				h.Text(func(t *rx.Track) string { return text(row.Get(t)) }))
		})
	}
	return h.Li(amountRowStyle.Sheet(), nameBeside,
		h.Div(
			h.Div(amountRowHeadStyle.Sheet(),
				h.Strong(h.Text(func(t *rx.Track) string { return row.Get(t).Title })),
				h.If(func(t *rx.Track) bool { return o.OnTag != nil && row.Get(t).Tag != "" }, func(ctx context.Context) h.Node {
					return Button(ctx, kit.ButtonOpts{
						Common: kit.Common{
							ID:   "tag-" + row.Peek().ID,
							Size: kit.SizeSm,
							Attrs: []h.Item{h.BindAttr("aria-label", func(t *rx.Track) string {
								r := row.Get(t)
								if r.TagLabel != "" {
									return r.TagLabel
								}
								return r.Tag
							})},
						},
						Label:   kit.Fn(func(t *rx.Track) string { return row.Get(t).Tag }),
						Variant: kit.Ghost,
						OnClick: func() { o.OnTag(row.Peek().ID) },
					})
				}),
			),
			line(noteStyle.Sheet(), func(r AmountRow) string { return r.Detail }),
			h.Div(h.Aria("live", "polite"), line(amountRowNoteStyle.Sheet(), func(r AmountRow) string { return r.Note }))),
		h.IfElse(func(t *rx.Track) bool { return row.Get(t).Worked },
			func(context.Context) h.Node {
				return h.P(workedStyle.Sheet(), h.Text(func(t *rx.Track) string {
					if amount := row.Get(t).Amount; amount != nil {
						return AmountText(*amount)
					}
					return ""
				}))
			},
			func(ctx context.Context) h.Node { return fieldView(ctx, "amount-"+row.Peek().ID, plainOf(field), nil) }))
}

func sameAmount(a, b *money.Money) bool { return a == b || a != nil && b != nil && *a == *b }
