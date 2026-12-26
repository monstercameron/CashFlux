// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"time"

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
			Title: text(func(ctx context.Context, s story) string { title, _ := s.nothing(ctx); return title.String(ctx) }),
			Text:  text(func(ctx context.Context, s story) string { _, why := s.nothing(ctx); return why.String(ctx) })},
		Picture: design.LinePicture(design.LineOpts{
			Line: line(func(p investments.Point) money.Money { return p.Worth }), Name: text(func(ctx context.Context, _ story) string { return i18n.T(ctx, "web.investments.did.worth") }),
			Other: line(func(p investments.Point) money.Money { return p.PaidIn }), OtherName: text(dotted), Between: true,
			Says: func(t *rx.Track, day time.Time) string { return now(t).gained(ctx, day) },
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

// gained says how far the two lines are apart on a day.
func (s story) gained(ctx context.Context, day time.Time) string {
	key := "web.investments.did.day."
	if s.compares {
		key = "web.investments.did.day.index."
	}
	for _, point := range s.points() {
		if point.Day.Equal(day) && !point.Gain.IsZero() {
			return design.Say(key+direction(point.Gain), design.Word("amount", design.FullAmount(absOrSame(point.Gain))), design.Word("index", s.IndexName)).String(ctx)
		}
	}
	return ""
}

// nothing says why there is nothing to draw.
func (s story) nothing(ctx context.Context) (title, why design.Sentence) {
	switch {
	case s.Result == nil && len(s.ResultMissing) > 0:
		return design.Say("web.investments.did.noRate"), design.Say("web.investments.did.noRate.by", currencies(ctx, s.ResultMissing))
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
		return compared(ctx, s.Page).String(ctx)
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

// compared says what the same money would be worth in the index, and on which day when its values end
// before today.
func compared(ctx context.Context, p investments.Page) design.Sentence {
	index := design.Word("index", p.IndexName)
	if p.Index == nil {
		return design.Say("web.investments.did.index.none", index)
	}
	key := "web.investments.did.index." + map[string]string{"up": "more", "down": "less", "same": "same"}[direction(p.Index.Gap)]
	if p.Index.Ended {
		key += ".ended"
	}
	return design.Say(key, index, design.Word("until", design.Day(ctx, p.Index.Until, p.Today)), design.Word("amount", whole(p.Index.Worth)), design.Word("gap", whole(p.Index.Gap)))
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
