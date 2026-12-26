// SPDX-License-Identifier: MIT

package investments

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sum leads from what there was to what there is. The picture has the message, so it starts closed.
func (p *page) sum(ctx context.Context, data rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return data(t).Result != nil }, func(ctx context.Context) h.Node {
		return design.Panel(ctx, widgets.PanelOpts{
			Common: kit.Common{ID: "sum"}, Title: kit.Msg("web.investments.sum"), HeadingLevel: 2, Collapsible: true, Open: rx.New(false),
			Body: func(ctx context.Context) h.Node { return addsUp(ctx, p.story(data)) },
		})
	})
}

func addsUp(ctx context.Context, now rx.Getter[story]) h.Node {
	return h.Key(func(t *rx.Track) investments.Result { return *orNone(now(t).Result) }, func(ctx context.Context, r investments.Result) h.Node {
		s := now(rx.Untracked())
		from := design.Word("day", design.Day(ctx, s.From, s.Today))
		var items []widgets.Description
		row := func(key string, amount money.Money, signed bool) {
			items = append(items, widgets.Description{
				Term: kit.Lit(design.Say(key, from).String(ctx)),
				Content: func(ctx context.Context) h.Node {
					return design.Amount(ctx, design.AmountOpts{Value: amount, Signed: signed})
				},
			})
		}
		moved := func(key string, amount money.Money, out bool) {
			if amount.IsZero() {
				return
			}
			if out {
				amount = negOrSame(amount)
			}
			row(key, amount, true)
		}
		row("web.investments.sum.start", r.Start, false)
		moved("web.investments.sum.in", r.In, false)
		moved("web.investments.sum.out", r.Out, true)
		moved("web.investments.sum.income", r.Income, false)
		moved("web.investments.sum.prices", r.Prices, false)
		moved("web.investments.sum.fees", r.Fees, true)
		row("web.investments.sum.now", r.Now, false)
		return h.Fragment(
			widgets.Descriptions(ctx, widgets.DescriptionsOpts{Inline: true, Items: items}),
			says(ctx, func(t *rx.Track) []design.Sentence {
				if s := now(t); s.Result != nil {
					return follows(ctx, s)
				}
				return nil
			}),
		)
	})
}

func orNone(r *investments.Result) *investments.Result {
	if r == nil {
		return &investments.Result{}
	}
	return r
}

// follows says what the dotted line follows, and how good the result is in percent.
func follows(ctx context.Context, s story) []design.Sentence {
	from := design.Word("day", design.Day(ctx, s.From, s.Today))
	out := []design.Sentence{design.Say("web.investments.did.dots.before", from)}
	switch index := design.Word("index", s.IndexName); {
	case s.compares && s.Index != nil:
		out[0] = design.Say("web.investments.did.index.dots", index, from)
		if s.Index.Ended {
			out = append(out, design.Say("web.investments.did.index.ended", index, design.Word("until", design.Day(ctx, s.Index.Until, s.Today))))
		}
	case s.allTime:
		out[0] = design.Say("web.investments.did.dots")
	}
	out = append(out, returned("web.investments.sum.return", s.Result.Return, s.Result.Yearly, from)...)
	return append(out, returned("web.investments.sum.yours", s.Result.Yours, s.Result.Yearly, from)...)
}

// returned says a result in percent, and over which time.
func returned(key string, value *int64, yearly bool, from design.Part) []design.Sentence {
	if value == nil {
		return nil
	}
	n := *value
	if n < 0 {
		key = key + ".down"
		if abs, err := money.Abs(n); err == nil {
			n = abs
		}
	}
	if yearly {
		key += ".yearly"
	}
	return []design.Sentence{design.Say(key, design.Word("percent", tenths(n)), from)}
}
