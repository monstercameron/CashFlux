// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// KeyFigureOpts parameterises KeyFigure.
type KeyFigureOpts struct {
	// Title says what the figure is: "You can spend".
	Title kit.Text
	// Figure is the amount, and Tone its colour. A nil Tone leaves it plain.
	Figure rx.Getter[kernel.Total]
	Tone   rx.Getter[Tone]
	// Said leaves the large amount out, where the answer of the page has just said it. What is left
	// is how it adds up.
	Said bool
	// Note is what else has to be said about it, such as a balance nobody has confirmed.
	Note rx.Getter[[]Sentence]
	// Rows are how it adds up, from top to bottom, and Sum names their last line, whose amount is
	// the figure again. Of a Row they show Title, Href, Detail, Total, Reading, Tone and Signed.
	Rows rx.Getter[[]Row]
	Sum  kit.Text
	// Whole leaves the cents out of all its amounts, for an estimate.
	Whole bool
}

var (
	keyFigureStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("container-type: inline-size; display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs)"))
	}}
	keyTitle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("margin: 0; font-family: var(--fw-font-display); font-size: var(--fw-text-lg); font-weight: var(--fw-weight-semibold); line-height: var(--fw-leading-tight); color: var(--fw-fg)"))
	}}
	keyAmount = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append(toneRules(), css.Decls("margin: 0; font-family: var(--fw-font-display); font-size: clamp(2rem, 11cqi, 3.25rem); font-weight: var(--fw-weight-semibold); font-variant-numeric: lining-nums; line-height: 1.1; letter-spacing: -0.01em; white-space: nowrap"))...)
	}}
	// Beside an amount in large text a name would have room for one letter. There the amount goes below it.
	sumList = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; column-gap: var(--fw-space-md); margin: 0; padding: var(--fw-space-sm) 0 0; list-style: none"),
			css.Container(slimList, css.Decls("grid-template-columns: minmax(0, 1fr)")))
	}}
	sumRow = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; display: grid; grid-template-columns: subgrid; align-items: baseline; padding-block: var(--fw-space-xs); border-block-start: var(--fw-line-subtle); line-height: var(--fw-leading-normal)"))
	}}
	sumWords = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; min-width: 0; overflow-wrap: break-word"))
	}}
	sumDetail = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("font-size: var(--fw-text-sm); color: var(--fw-muted)"))
	}}
	sumEnd = ds.Lazy{Build: func() css.Sheet { return css.Style(css.Decls("text-align: end")) }}
	// The result stands under a line and on two, as at the foot of a ledger.
	sumLast = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("grid-column: 1 / -1; display: grid; grid-template-columns: subgrid; align-items: baseline; padding-block: var(--fw-space-xs) 0; border-block-start: var(--fw-border-width) solid var(--fw-fg); font-weight: var(--fw-weight-semibold)"))
	}}
	sumTwice = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("padding-block-end: 0.1em; border-block-end: 0.25rem double var(--fw-fg); text-align: end"))
	}}
)

// KeyFigure is the amount a page is about, in a panel of its own with how it adds up.
func KeyFigure(ctx context.Context, o KeyFigureOpts) h.Node {
	id := a11y.UseID(ctx, "key-figure")
	tone := func(t *rx.Track) Tone {
		if o.Tone == nil {
			return Plain
		}
		return o.Tone(t)
	}
	return Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{Attrs: []h.Item{h.Aria("labelledby", id)}},
		Body: func(ctx context.Context) h.Node {
			items := []h.Item{keyFigureStyle.Sheet(), h.H2(keyTitle.Sheet(), h.ID(id), o.Title.Node(ctx))}
			if !o.Said {
				items = append(items, h.P(keyAmount.Sheet(), toneAttr(tone), Counting(ctx, "key figure", func(t *rx.Track) string { return o.large(o.Figure(t).Amount) })))
			}
			items = append(items, h.If(func(t *rx.Track) bool { return len(o.Figure(t).Missing) > 0 }, func(ctx context.Context) h.Node {
				language := i18n.Locale(ctx)
				return h.P(noteStyle.Sheet(), h.Text(func(t *rx.Track) string { language(t); now := o.Figure(t); return missingText(ctx, &now) }))
			}))
			if o.Note != nil {
				items = append(items, h.If(func(t *rx.Track) bool { return len(o.Note(t)) > 0 }, func(ctx context.Context) h.Node { return says(ctx, noteStyle.Sheet(), o.Note) }))
			}
			if o.Rows != nil {
				items = append(items, o.sum(ctx))
			}
			return h.Div(items...)
		},
	})
}

func (o KeyFigureOpts) sum(ctx context.Context) h.Node {
	row := func(_ context.Context, item rx.Read[Row], _ rx.Read[int]) h.Node {
		return h.Li(sumRow.Sheet(), h.Data("row", item.Peek().ID), h.Key(func(t *rx.Track) string { return shapeOf(item.Get(t)) }, func(ctx context.Context, _ string) h.Node {
			words := []h.Item{sumWords.Sheet(), o.title(ctx, item)}
			if item.Peek().Detail != "" {
				words = append(words, h.T(" "), h.Span(sumDetail.Sheet(), rowText(item, func(r Row) string { return r.Detail })))
			}
			return h.Fragment(h.Span(words...), h.T(" "), h.Span(sumEnd.Sheet(), rowEnd(ctx, item)))
		}))
	}
	items := []h.Item{sumList.Sheet(), h.Role("list"), h.ForSlice(o.rows, func(r Row) string { return r.ID }, sameRow, row)}
	if !o.Sum.Zero() {
		items = append(items, h.Li(sumLast.Sheet(), h.Span(o.Sum.Node(ctx)), h.T(" "), h.Span(sumTwice.Sheet(), h.Key(func(t *rx.Track) string { return FullAmount(o.Figure(t).Amount) }, func(ctx context.Context, _ string) h.Node {
			if o.Whole {
				return h.T(Whole(o.Figure(rx.Untracked()).Amount))
			}
			return Amount(ctx, AmountOpts{Value: o.Figure(rx.Untracked()).Amount})
		}))))
	}
	return h.Ul(items...)
}

// large writes the main figure.
func (o KeyFigureOpts) large(m money.Money) string {
	if o.Whole {
		return Whole(m)
	}
	return AmountText(m)
}

// rows are Rows, with their amounts written without cents when those would say too much.
func (o KeyFigureOpts) rows(t *rx.Track) []Row {
	if !o.Whole {
		return o.Rows(t)
	}
	out := slices.Clone(o.Rows(t))
	for i, row := range out {
		if row.Reading == "" && row.Total != nil {
			out[i].Reading = Whole(row.Total.Amount)
			if row.Signed && row.Total.Amount.Amount > 0 {
				out[i].Reading = "+" + out[i].Reading
			}
		}
	}
	return out
}

func (o KeyFigureOpts) title(ctx context.Context, item rx.Read[Row]) h.Node {
	text := rowText(item, func(r Row) string { return r.Title })
	if item.Peek().Href == "" {
		return h.Span(text)
	}
	return link(ctx, func(t *rx.Track) string { return item.Get(t).Href }, linkStyle.Sheet(), text)
}
