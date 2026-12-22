// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func msg(ctx context.Context, key string, args ...i18n.Arg) string {
	return i18n.T(ctx, "web.planning."+key, args...)
}

func plural(ctx context.Context, key string, count int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, "web.planning."+key, float64(count), append(args, i18n.Int("count", count))...)
}

func say(key string, parts ...design.Part) design.Sentence {
	return design.Say("web.planning."+key, parts...)
}

func sayCount(key string, count int, parts ...design.Part) design.Sentence {
	return design.SayCount("web.planning."+key, count, parts...)
}

// whole writes an amount for a sentence: without its cents, unless they are all there is.
func whole(m money.Money) string {
	if text := design.Whole(m); text != design.Whole(money.New(0, m.Currency)) {
		return text
	}
	return design.AmountText(m)
}

// figure is the amount a sentence is about, and amount one that explains it.
func figure(name string, m money.Money, tone design.Tone) design.Part {
	return design.Figure(name, whole(m), tone)
}

func amount(name string, m money.Money) design.Part { return design.Word(name, whole(m)) }

func month(name string, day time.Time) design.Part { return design.Word(name, design.Month(day)) }

// on writes a day after a verb: "on Jan 2", but "tomorrow".
func on(ctx context.Context, day, today time.Time) string {
	text := design.Day(ctx, day, today)
	for _, near := range []string{"web.day.yesterday", "web.day.today", "web.day.tomorrow"} {
		if text == i18n.T(ctx, near) {
			return text
		}
	}
	return msg(ctx, "on", i18n.Str("day", text))
}

func currencies(codes []string) design.Part {
	return design.Word("currencies", strings.Join(codes, ", "))
}

// partial adds that a figure is not complete. Such a figure must not look as if it were.
func partial(answer []design.Sentence, missing []string) []design.Sentence {
	if len(missing) == 0 {
		return answer
	}
	return append(answer, say("partial", currencies(missing)))
}

// links are the ways on from an answer.
func links(ctx context.Context, canEdit bool, missing []string, more ...widgets.Action) []widgets.Action {
	out := []widgets.Action{{ID: "basis", Label: kit.Msg("web.planning.basis"), Href: openHref(openBasis)}}
	if canEdit && len(missing) > 0 {
		out = append(out, addRate(ctx, missing))
	}
	return append(out, more...)
}

func addRate(ctx context.Context, missing []string) widgets.Action {
	return widgets.Action{ID: "rate", Label: kit.Lit(msg(ctx, "rate", i18n.Str("currencies", strings.Join(missing, ", ")))), Href: currencyRates}
}

// withoutRate is the answer when nothing can be worked out until there is a rate.
func withoutRate(ctx context.Context, canEdit bool, missing []string) *design.Opening {
	if len(missing) == 0 {
		return nil
	}
	o := &design.Opening{Answer: []design.Sentence{say("noRate", currencies(missing))}}
	if canEdit {
		o.Links = []widgets.Action{addRate(ctx, missing)}
	}
	return o
}

// entry is a line of a sum: what it is, and an amount or words.
type entry struct {
	term   string
	amount *money.Money
	text   string
	signed bool
}

func plain(term string, m money.Money) entry { return entry{term: term, amount: &m} }

func signed(term string, m money.Money) entry { return entry{term: term, amount: &m, signed: true} }

func worded(term, text string) entry { return entry{term: term, text: text} }

// sum lists entries with their amounts under one another. Nothing in it can hold the focus, so it is
// drawn again when it changes.
func sum(entries rx.Getter[[]entry]) h.Node {
	return h.Key(func(t *rx.Track) string {
		var shape strings.Builder
		for _, e := range entries(t) {
			fmt.Fprint(&shape, e.term, "\x00", e.text, "\x00", e.signed)
			if e.amount != nil {
				fmt.Fprint(&shape, *e.amount)
			}
		}
		return shape.String()
	}, func(ctx context.Context, shape string) h.Node {
		if shape == "" {
			return h.Fragment()
		}
		var items []widgets.Description
		for _, e := range entries(rx.Untracked()) {
			item := widgets.Description{Term: kit.Lit(e.term), Value: kit.Lit(e.text)}
			if e.amount != nil {
				item.Content = func(ctx context.Context) h.Node {
					return design.Amount(ctx, design.AmountOpts{Value: *e.amount, Signed: e.signed})
				}
			}
			items = append(items, item)
		}
		return widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: items, Inline: true})
	})
}

// note is a quiet line that is there while it has words.
func note(text rx.Getter[string]) h.Node {
	return h.If(func(t *rx.Track) bool { return text(t) != "" }, func(context.Context) h.Node { return h.P(ds.Muted, h.Text(text)) })
}

func paragraph(ctx context.Context, text string) h.Node { return h.P(ds.Prose, h.T(text)) }

func days(points []planning.DayAmount) []design.DayAmount {
	out := make([]design.DayAmount, len(points))
	for i, point := range points {
		out[i] = design.DayAmount{Day: point.Day, Amount: point.Amount}
	}
	return out
}

// firstDay is what is known about a line ahead, and laterDays what is expected.
func firstDay(points []planning.DayAmount) []design.DayAmount {
	if len(points) == 0 {
		return nil
	}
	return days(points[:1])
}

func laterDays(points []planning.DayAmount) []design.DayAmount {
	if len(points) == 0 {
		return nil
	}
	return days(points[1:])
}
