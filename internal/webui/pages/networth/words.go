// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// size writes an amount for a sentence whose words already say the direction.
func size(m money.Money) string {
	if plain, err := m.AbsChecked(); err == nil {
		m = plain
	}
	return design.AmountText(m)
}

// opened is the day the time shown begins.
func opened(ctx context.Context, p networth.Page) string {
	return design.Day(ctx, p.Window.From, p.Today)
}

func currencies(codes []string) design.Part {
	return design.Word("currencies", strings.Join(codes, ", "))
}

// leftOut names the accounts that are in no figure, and says why.
func leftOut(page rx.Getter[networth.Page]) h.Node {
	return says(func(t *rx.Track) []design.Sentence {
		names := map[networth.Exclusion][]string{}
		for _, account := range page(t).LeftOut {
			names[account.LeftOut] = append(names[account.LeftOut], account.Name)
		}
		var out []design.Sentence
		for _, why := range []networth.Exclusion{networth.ByChoice, networth.NoRate} {
			if len(names[why]) > 0 {
				out = append(out, design.Say("web.networth.left."+string(why), design.Word("accounts", strings.Join(names[why], ", "))))
			}
		}
		return out
	})
}

func plural(ctx context.Context, key string, count int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(count), append(args, i18n.Int("count", count))...)
}

// says is a paragraph in a panel or a drawer, drawn again when its words change.
func says(sentences rx.Getter[[]design.Sentence]) h.Node {
	return h.Key(func(t *rx.Track) string {
		var text strings.Builder
		for _, s := range sentences(t) {
			text.WriteString(s.Key)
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
}

// few is how many rows a list shows before a press shows the rest.
const few = 5

// shortList shows the first rows of a list and a button for the rest. One row more than that is
// shown as well, because the button would take its place.
func shortList(ctx context.Context, label kit.Text, rows rx.Getter[[]design.Row]) h.Node {
	all := rx.New(false)
	more := func(t *rx.Track) int { return len(rows(t)) - few }
	return h.Fragment(
		design.Rows(ctx, design.RowsOpts{Label: label, Plain: true, Rows: func(t *rx.Track) []design.Row {
			list := rows(t)
			if more(t) > 1 && !all.Get(t) {
				return list[:few]
			}
			return list
		}}),
		h.If(func(t *rx.Track) bool { return more(t) > 1 }, func(ctx context.Context) h.Node {
			return h.Div(kit.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{Size: kit.SizeSm, Attrs: []h.Item{h.BindAttr("aria-expanded", func(t *rx.Track) string {
					if all.Get(t) {
						return "true"
					}
					return "false"
				})}},
				Variant: kit.Ghost,
				Label: kit.Fn(func(t *rx.Track) string {
					if all.Get(t) {
						return i18n.T(ctx, "web.networth.showFewer")
					}
					return i18n.T(ctx, "web.networth.showMore", i18n.Int("count", more(t)))
				}),
				OnClick: func() { all.Set(!all.Peek()) },
			}))
		}),
	)
}
