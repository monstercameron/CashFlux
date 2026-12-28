// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// whole writes an amount for a sentence: without its cents, unless they are all there is.
func whole(m money.Money) string {
	if text := design.Whole(m); text != design.Whole(money.New(0, m.Currency)) {
		return text
	}
	return design.AmountText(m)
}

// size is whole for a sentence whose words already say the direction.
func size(m money.Money) string {
	if plain, err := m.AbsChecked(); err == nil {
		m = plain
	}
	return whole(m)
}

// opened is the day the time shown begins.
func opened(p networth.Page) string { return date(p.Window.From, p.Today) }

// date writes a day for a sentence that says "on" before it, where "yesterday" cannot stand.
func date(day, today time.Time) string {
	if day.Year() == today.Year() {
		return design.DaySaid(day, design.DayShort)
	}
	return design.DaySaid(day, design.DayFull)
}

// alone writes a day that stands by itself, such as under a column: "Today", "Mar 3".
func alone(ctx context.Context, day, today time.Time) string {
	text := design.DayAlone(ctx, day, today)
	_, first := utf8.DecodeRuneInString(text)
	return strings.ToUpper(text[:first]) + text[first:]
}

func joinCurrencies(ctx context.Context, codes []string) string {
	return strings.Join(codes, i18n.T(ctx, "web.networth.sep"))
}

func currencies(ctx context.Context, codes []string) design.Part {
	return design.Word("currencies", joinCurrencies(ctx, codes))
}

func plural(ctx context.Context, key string, count int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(count), append(args, design.Count("count", count))...)
}

// says is a paragraph in a panel or a drawer, drawn again when its words or the language change.
func says(sentences rx.Getter[[]design.Sentence]) h.Node {
	return h.If(rx.Const(true), func(ctx context.Context) h.Node {
		language := design.Tongue(ctx)
		return h.Key(func(t *rx.Track) string {
			list := sentences(t)
			if len(list) == 0 {
				return ""
			}
			var text strings.Builder
			text.WriteString(language(t))
			for _, s := range list {
				text.WriteString(s.Key + strconv.Itoa(s.Count))
				for _, part := range s.Parts {
					text.WriteString(" " + part.Text)
				}
			}
			return text.String()
		}, func(ctx context.Context, text string) h.Node {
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
	})
}

// few is how many rows a list shows before a press shows the rest.
const few = 5

// shortList shows the first rows of a list and a button for the rest.
func shortList(ctx context.Context, label kit.Text, rows rx.Getter[[]design.Row]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: label, Plain: true, Limit: few, Rows: rows})
}
