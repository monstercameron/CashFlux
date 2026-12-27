// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// whole writes an amount for a sentence: without its cents, unless they are all there is, and without
// a sign, because the words say the direction.
func whole(m money.Money) string {
	if plain, err := m.AbsChecked(); err == nil {
		m = plain
	}
	if text := design.Whole(m); text != design.Whole(money.New(0, m.Currency)) {
		return text
	}
	return design.AmountText(m)
}

// exact writes an amount in full and without a sign.
func exact(m money.Money) string {
	if plain, err := m.AbsChecked(); err == nil {
		m = plain
	}
	return design.AmountText(m)
}

// decimal writes an exact number with at least so many decimals: "19.6", "1,204", "0.000023".
func decimal(d investments.Decimal, least int) string {
	number, fraction, _ := strings.Cut(money.FormatMinor(int64(d), investments.DecimalPlaces), ".")
	fraction = strings.TrimRight(fraction, "0")
	fraction += strings.Repeat("0", max(least-len(fraction), 0))
	if fraction != "" {
		number += "." + fraction
	}
	return money.Group(number)
}

// price writes what one of a holding costs, with as many decimals as it has.
func price(p investments.Price) string {
	return currency.Symbol(p.Currency) + decimal(p.Units, currency.Decimals(p.Currency))
}

// howMany writes how much is held: "19.6 shares", "1 coin", "2 contracts". A bond or a holding nobody
// has sorted has no unit, and is only a number.
func howMany(ctx context.Context, d investments.Decimal, unit investments.Unit) string {
	number := decimal(d, 0)
	if unit == investments.NoUnit {
		return number
	}
	count := 2.0 // float: it only picks between one and many
	if number == "1" {
		count = 1
	}
	return i18n.Plural(ctx, "web.investments.unit."+string(unit), count, i18n.Str("shares", number))
}

// many puts how much it is into a text: "19.6 shares bought".
func many(ctx context.Context, key string, d investments.Decimal, unit investments.Unit) string {
	return i18n.T(ctx, key, i18n.Str("shares", howMany(ctx, d, unit)))
}

// tenths writes a number of tenths: "11.4", or "11" when nothing follows the point.
func tenths(n int64) string {
	return strings.TrimSuffix(money.FormatMinor(n, 1), ".0")
}

func percent(n int64) string { return strconv.FormatInt(n, 10) }

func plural(ctx context.Context, key string, count int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(count), append(args, design.Count("count", count))...)
}

func joinCurrencies(ctx context.Context, codes []string) string {
	return strings.Join(codes, i18n.T(ctx, "web.investments.sep"))
}

func currencies(ctx context.Context, codes []string) design.Part {
	return design.Word("currencies", joinCurrencies(ctx, codes))
}

func absOrSame(m money.Money) money.Money {
	if plain, err := m.AbsChecked(); err == nil {
		return plain
	}
	return m
}

func negOrSame(m money.Money) money.Money {
	if neg, err := m.NegChecked(); err == nil {
		return neg
	}
	return m
}

func mergeMissing(lists ...[]string) []string {
	var all []string
	for _, list := range lists {
		all = append(all, list...)
	}
	if len(all) == 0 {
		return nil
	}
	slices.Sort(all)
	return slices.Compact(all)
}

func figure(name, text string) design.Part { return design.Figure(name, text, design.Plain) }

func total(m money.Money) *kernel.Total { return &kernel.Total{Amount: m} }

// priced says what one costs and since when.
func priced(ctx context.Context, p *investments.Price, day, today time.Time) string {
	switch {
	case p == nil:
		return i18n.T(ctx, "web.investments.price.none")
	case day.IsZero():
		return i18n.T(ctx, "web.investments.price.undated", i18n.Str("price", price(*p)))
	}
	return i18n.T(ctx, "web.investments.price", i18n.Str("price", price(*p)), i18n.Str("day", design.Day(ctx, day, today)))
}

// says is a paragraph in a panel or a drawer, drawn again when its words change.
func says(ctx context.Context, sentences rx.Getter[[]design.Sentence]) h.Node {
	return h.Key(func(t *rx.Track) string { return written(ctx, sentences(t)) }, func(ctx context.Context, text string) h.Node {
		if text == "" {
			return h.Fragment()
		}
		items := []h.Item{ds.Prose}
		for i, s := range sentences(rx.Untracked()) {
			if i > 0 {
				items = append(items, h.T(" "))
			}
			items = append(items, s.Nodes(ctx))
		}
		return h.P(items...)
	})
}

// written joins sentences to one text.
func written(ctx context.Context, sentences []design.Sentence) string {
	out := make([]string, len(sentences))
	for i, s := range sentences {
		out[i] = s.String(ctx)
	}
	return strings.Join(out, " ")
}

// note is a quiet line that is only there while it says something.
func note(text rx.Getter[string]) h.Node {
	return h.If(func(t *rx.Track) bool { return text(t) != "" }, func(context.Context) h.Node { return h.P(ds.Muted, h.Text(text)) })
}

// problem says in words why something did not work.
func (p *page) problem(ctx context.Context, err error) kit.Text {
	return kit.Lit(design.Use(ctx).Problem(err))
}
