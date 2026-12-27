// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// size writes an amount in a sentence whose words already say the direction.
func size(m money.Money) string {
	if plain, err := m.AbsChecked(); err == nil {
		m = plain
	}
	return design.AmountText(m)
}

func plural(ctx context.Context, key string, count int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(count), append(args, design.Count("count", count))...)
}

// often writes how often something comes. inside is for the middle of a sentence.
func often(ctx context.Context, rhythm string, inside bool) string {
	if inside {
		rhythm += ".in"
	}
	return i18n.T(ctx, "web.recurring.every."+rhythm)
}

// options are choices whose last word of the copy key is their value.
func options(prefix string, values ...string) []kit.Option {
	out := make([]kit.Option, len(values))
	for i, value := range values {
		out[i] = kit.Option{Value: value, Label: kit.Msg(prefix + value)}
	}
	return out
}

// todo is the address of a new to-do with this title.
func todo(ctx context.Context, key, name string) string {
	return todoFor(i18n.T(ctx, key, i18n.Str("name", name)))
}

func todoFor(title string) string {
	return "/todo?" + url.Values{design.OpenKey: {design.OpenNew}, "title": {title}}.Encode()
}

// says is a paragraph in a panel or a drawer, drawn again when its words change.
func says(ctx context.Context, sentences rx.Getter[[]design.Sentence]) h.Node {
	return h.Key(func(t *rx.Track) string {
		text := ""
		for _, s := range sentences(t) {
			text += s.String(ctx) + "\n"
		}
		return text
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
}
