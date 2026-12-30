// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// zeroDecimals avoids allocating strings.Repeat("0", digits) on every AmountText call.
var zeroDecimals = [...]string{"", ".0", ".00", ".000", ".0000"}

// AmountText returns an amount in full, for sentences: "$1,204.50", or "$1,204" when there are no
// cents.
func AmountText(m money.Money) string {
	text := FullAmount(m)
	if digits := currency.Decimals(m.Currency); digits > 0 {
		suffix := ""
		if digits < len(zeroDecimals) {
			suffix = zeroDecimals[digits]
		} else {
			suffix = "." + strings.Repeat("0", digits)
		}
		text = strings.TrimSuffix(text, suffix)
	}
	return text
}

// FullAmount returns an amount as people read it, always with its cents: "$630.00". Use it for amounts
// in a list, a column or a chart, where they stand under each other. AmountText is for sentences.
func FullAmount(m money.Money) string {
	return withMinus(money.FormatAccounting(m.Amount, currency.Decimals(m.Currency), symbolOf(m.Currency)))
}

// symbolOf returns what stands before an amount. Letters keep a space to the number, which never
// breaks: "CHF 18.50", but "$18.50" and "CA$18.50".
func symbolOf(code string) string {
	symbol := currency.Symbol(code)
	if last, _ := utf8.DecodeLastRuneInString(symbol); unicode.IsLetter(last) {
		return symbol + "\u00a0"
	}
	return symbol
}

// withMinus writes money going out with a minus sign, where accountants use brackets.
// A word joiner (U+2060) keeps the sign attached to the currency symbol and digits across line wraps.
func withMinus(text string) string {
	if inside, negative := strings.CutPrefix(text, "("); negative {
		return "\u2212\u2060" + strings.TrimSuffix(inside, ")")
	}
	return text
}

// Whole returns an amount without its cents, rounded half away from zero, for totals in sentences:
// "$182,400".
func Whole(m money.Money) string {
	unit := int64(1)
	for range currency.Decimals(m.Currency) {
		unit *= 10
	}
	units, rest := m.Amount/unit, m.Amount%unit
	switch {
	case rest >= unit-rest && rest > 0:
		units++
	case -rest >= unit+rest && rest < 0:
		units--
	}
	return withMinus(money.FormatAccounting(units, 0, symbolOf(m.Currency)))
}

// PlotValue returns an amount as a number for the length of a bar or the height of a line. It is
// not for texts or sums: a float cannot hold every amount.
func PlotValue(m money.Money) float64 { return currency.MajorFromMinor(m.Amount, m.Currency) }

// AmountOpts parameterises Amount.
type AmountOpts struct {
	Value money.Money
	// Tone colours the figure. Money coming in is Good; ordinary spending stays Plain.
	Tone Tone
	// Signed puts a plus before money coming in, for lists that mix both directions.
	Signed bool
	// Whole drops cents (rounded half away from zero) for compact summaries such as calendar weeks.
	Whole bool
}

var amountStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("font-variant-numeric: tabular-nums lining-nums; white-space: nowrap"),
		css.AttrSel(`[data-tone="good"]`, css.Decls("color: var(--fw-emerald)")),
		css.AttrSel(`[data-tone="watch"]`, css.Decls("color: var(--fw-amber)")),
		css.AttrSel(`[data-tone="bad"]`, css.Decls("color: var(--fw-signal)")))
}}

// Amount shows an amount with all its decimals, so that a column of them lines up.
func Amount(_ context.Context, o AmountOpts) h.Node {
	text := FullAmount(o.Value)
	if o.Whole {
		text = Whole(o.Value)
	}
	if o.Signed && o.Value.Amount > 0 {
		text = "+" + text
	}
	return h.Span(amountStyle.Sheet(), h.Attr("data-tone", string(o.Tone)), h.T(text))
}

// Total shows a total, and which currencies it leaves out for want of an exchange rate.
func Total(ctx context.Context, total kernel.Total, o AmountOpts) h.Node {
	o.Value = total.Amount
	if len(total.Missing) == 0 {
		return Amount(ctx, o)
	}
	return h.Span(Amount(ctx, o), h.T(" "), h.Small(noteStyle.Sheet(),
		kit.Msg("web.total.missing", i18n.Str("currencies", Listed(ctx, total.Missing))).Node(ctx)))
}
