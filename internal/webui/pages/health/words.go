// SPDX-License-Identifier: MIT

package health

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const currencyRates = "/settings?view=currencies"

func openAddress(word string) string { return "?" + design.OpenKey + "=" + url.QueryEscape(word) }

// at is the address of a page with a query, given as names and values. Empty values are left out.
func at(path string, query ...string) string {
	values := url.Values{}
	for i := 0; i < len(query); i += 2 {
		if query[i+1] != "" {
			values.Set(query[i], query[i+1])
		}
	}
	if len(values) == 0 {
		return path
	}
	return path + "?" + values.Encode()
}

func dayWord(day time.Time) string { return day.Format(time.DateOnly) }

// whole writes an amount for a sentence: without its cents, unless they are all there is.
func whole(m money.Money) string {
	if text := design.Whole(m); text != design.Whole(money.New(0, m.Currency)) {
		return text
	}
	return design.AmountText(m)
}

func currencies(ctx context.Context, codes []string) design.Part {
	return design.Word("currencies", strings.Join(codes, i18n.T(ctx, "web.health.sep")))
}

// without names the currencies that a figure leaves out.
func without(ctx context.Context, codes []string) design.Sentence {
	return design.Say("web.health.part.missing", currencies(ctx, codes))
}

func plural(ctx context.Context, key string, count int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(count), append(args, design.Count("count", count))...)
}

// line is a name with its value.
type line struct{ name, value string }

// lines shows names with their values, drawn again when one of them changes.
func lines(get rx.Getter[[]line]) h.Node {
	return h.Key(func(t *rx.Track) string { return fmt.Sprint(get(t)) }, func(ctx context.Context, _ string) h.Node {
		var items []widgets.Description
		for _, l := range get(rx.Untracked()) {
			items = append(items, widgets.Description{Term: kit.Lit(l.name), Value: kit.Lit(l.value)})
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items})
	})
}

// rules are texts that say the same whatever the figures are.
func rules(ctx context.Context, keys ...string) h.Node {
	var out []h.Item
	for _, key := range keys {
		out = append(out, h.P(ds.Muted, kit.Msg(key).Node(ctx)))
	}
	return h.Fragment(out...)
}

// notes are quiet sentences, each on a line of its own.
func notes(get rx.Getter[[]string]) h.Node {
	return h.Key(func(t *rx.Track) string { return strings.Join(get(t), "\n") }, func(_ context.Context, _ string) h.Node {
		var out []h.Item
		for _, text := range get(rx.Untracked()) {
			out = append(out, h.P(ds.Muted, h.T(text)))
		}
		return h.Fragment(out...)
	})
}
