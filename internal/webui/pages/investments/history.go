// SPDX-License-Identifier: MIT

package investments

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// story is what the picture tells: what the investments were worth, against the money paid in or
// against the same money in the index.
type story struct {
	sheet
	compares bool
	allTime  bool
}

func (s story) points() []investments.Point {
	switch {
	case !s.compares:
		return s.Points
	case s.Index == nil:
		return nil
	}
	return s.Index.Points
}

func (p *page) story(data rx.Getter[sheet]) rx.Getter[story] {
	return func(t *rx.Track) story {
		s := data(t)
		return story{sheet: s, compares: s.IndexName != "" && p.is(viewKey, comparing)(t), allTime: p.is(monthsKey, allTime)(t)}
	}
}

// history is the picture of the page. It draws the value and, dotted, the money paid in, so that
// paying in does not look like a gain. With an index the dotted line can be the same money in that
// index.
func (p *page) history(ctx context.Context, data rx.Getter[sheet]) h.Node {
	name := func(t *rx.Track) string { return data(t).IndexName }
	now := p.story(data)
	line := func(pick func(investments.Point) money.Money) rx.Getter[[]design.DayAmount] {
		return func(t *rx.Track) []design.DayAmount {
			list := now(t).points()
			out := make([]design.DayAmount, len(list))
			for i, point := range list {
				out[i] = design.DayAmount{Day: point.Day, Amount: pick(point)}
			}
			return out
		}
	}
	text := func(say func(context.Context, story) string) kit.Text {
		return kit.Fn(func(t *rx.Track) string { return say(ctx, now(t)) })
	}
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID: "value", Title: text(message), Note: func(t *rx.Track) []design.Sentence { return legend(ctx, now(t)) },
		Control: func(ctx context.Context) h.Node {
			return h.Key(name, func(ctx context.Context, index string) h.Node {
				if index == "" {
					return p.months(ctx)
				}
				return sideBySide(ctx, p.months, func(ctx context.Context) h.Node {
					return p.segmented(ctx, viewKey, "web.investments.did.view", way{label: kit.Msg("web.investments.did.money")}, way{word: comparing, label: kit.Lit(index)})
				})
			})
		},
		IsEmpty: func(t *rx.Track) bool { return len(now(t).points()) < 2 },
		Empty: &widgets.EmptyOpts{HeadingLevel: 3,
			Title: text(func(ctx context.Context, s story) string { title, _ := s.nothing(); return title.String(ctx) }),
			Text:  text(func(ctx context.Context, s story) string { _, why := s.nothing(); return why.String(ctx) })},
		Picture: design.LinePicture(design.LineOpts{
			Line: line(func(p investments.Point) money.Money { return p.Worth }), Name: text(func(ctx context.Context, _ story) string { return i18n.T(ctx, "web.investments.did.worth") }),
			Other: line(func(p investments.Point) money.Money { return p.PaidIn }), OtherName: text(dotted), Between: true,
		}),
	})
}

// dotted names the second line. Money that was there before the window opened may hold older gains, so
// only the whole history can call it paid in.
func dotted(ctx context.Context, s story) string {
	switch {
	case s.compares:
		return s.IndexName
	case s.allTime:
		return i18n.T(ctx, "web.investments.did.paid")
	}
	return i18n.T(ctx, "web.investments.did.before")
}

// nothing says why there is nothing to draw.
func (s story) nothing() (title, why design.Sentence) {
	switch {
	case s.Result == nil && len(s.ResultMissing) > 0:
		return design.Say("web.investments.did.noRate"), design.Say("web.investments.did.noRate.by", currencies(s.ResultMissing))
	case s.compares && s.Result != nil:
		return design.Say("web.investments.did.index.none", design.Word("index", s.IndexName)), design.Say("web.investments.did.index.add")
	}
	return design.Say("web.investments.did.started"), design.Say("web.investments.did.started.by")
}

// message is the title of the picture: how much of the change is new money, and how much is gain.
func message(ctx context.Context, s story) string {
	r := s.Result
	switch {
	case r == nil:
		return i18n.T(ctx, "web.investments.did.none")
	case s.compares:
		return compared(s.Page).String(ctx)
	}
	in, out := !r.In.IsZero(), !r.Out.IsZero()
	key := "web.investments.did.they."
	switch {
	case in && out:
		key = "web.investments.did.both."
	case in:
		key = "web.investments.did.in."
	case out:
		key = "web.investments.did.out."
	}
	return design.Say(key+direction(r.Earned), design.Word("in", whole(r.In)), design.Word("out", whole(r.Out)),
		design.Word("earned", whole(r.Earned)), design.Word("day", design.Day(ctx, s.From, s.Today))).String(ctx)
}

func direction(m money.Money) string {
	switch {
	case m.IsPositive():
		return "up"
	case m.IsNegative():
		return "down"
	}
	return "same"
}

// compared says what the same money would be worth in the index.
func compared(p investments.Page) design.Sentence {
	index := design.Word("index", p.IndexName)
	if p.Index == nil {
		return design.Say("web.investments.did.index.none", index)
	}
	key := map[string]string{"up": "more", "down": "less", "same": "same"}[direction(p.Index.Gap)]
	return design.Say("web.investments.did.index."+key, index, design.Word("amount", whole(p.Index.Worth)), design.Word("gap", whole(p.Index.Gap)))
}

// legend says how to read the picture. The rest is in "How it adds up". A loss here beside a gain at
// the top looks wrong until somebody says that the two count from different days.
func legend(ctx context.Context, s story) []design.Sentence {
	switch {
	case len(s.points()) < 2 || s.Result == nil:
		return nil
	case s.compares:
		return []design.Sentence{design.Say("web.investments.did.short.index", design.Word("index", s.IndexName))}
	}
	out := []design.Sentence{design.Say("web.investments.did.short")}
	top, here := s.Opening, s.Result.Earned
	key := ""
	switch {
	case s.allTime || len(top.Worth.Missing) > 0:
	case top.Way == investments.Up && here.IsNegative():
		key = "web.investments.did.longer.up"
	case top.Way == investments.Down && here.IsPositive():
		key = "web.investments.did.longer.down"
	}
	if key != "" {
		out = append(out, design.Say(key, design.Word("amount", whole(top.Gain.Amount)), design.Word("day", design.Day(ctx, s.From, s.Today))))
	}
	return out
}

// follows says what the dotted line follows, and how good the result is in percent.
func follows(ctx context.Context, s story) []design.Sentence {
	from := design.Word("day", design.Day(ctx, s.From, s.Today))
	dots := design.Say("web.investments.did.dots.before", from)
	switch {
	case s.compares && s.Index != nil:
		dots = design.Say("web.investments.did.index.dots", design.Word("index", s.IndexName), from, design.Word("until", design.Day(ctx, s.Index.Until, s.Today)))
	case s.allTime:
		dots = design.Say("web.investments.did.dots")
	}
	out := append([]design.Sentence{dots}, returned("web.investments.sum.return", s.Result.Return, s.Result.Yearly, from)...)
	return append(out, returned("web.investments.sum.yours", s.Result.Yours, s.Result.Yearly, from)...)
}

// returned says a result in percent, and over which time.
func returned(key string, value *int64, yearly bool, from design.Part) []design.Sentence {
	if value == nil {
		return nil
	}
	n := *value
	if n < 0 {
		key, n = key+".down", -n
	}
	if yearly {
		key += ".yearly"
	}
	return []design.Sentence{design.Say(key, design.Word("percent", tenths(n)), from)}
}

// sum leads from what there was to what there is. The picture has the message, so it starts closed.
func (p *page) sum(ctx context.Context, data rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return data(t).Result != nil }, func(ctx context.Context) h.Node {
		return widgets.Panel(ctx, widgets.PanelOpts{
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
				amount = amount.Neg()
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
