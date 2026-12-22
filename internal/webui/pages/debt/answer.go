// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (d *debts) opening(ctx context.Context, t *rx.Track) *design.Opening {
	frame, _ := d.frame.Get(t)
	page, ok := d.data.Get(t)
	if !ok || !frame.HasDebts {
		return nil
	}
	out := &design.Opening{Answer: answer(ctx, page)}
	if page.CanEdit {
		for _, concern := range page.Concerns {
			out.Attention = append(out.Attention, attention(concern))
		}
	}
	return out
}

// answer says what to pay next, then when it is all paid off.
func answer(ctx context.Context, page debt.Page) []design.Sentence {
	a := page.Answer
	name := design.Word("debt", a.Debt)
	switch a.Case {
	case debt.Pay:
		return []design.Sentence{payment(ctx, "web.debt.answer.pay", page), ending(a)}
	case debt.PayOff:
		return []design.Sentence{payment(ctx, "web.debt.answer.last", page), ending(a)}
	case debt.One:
		return []design.Sentence{payment(ctx, "web.debt.answer.one", page), design.Say("web.debt.answer.end.one", monthly(a), month(a.Done))}
	case debt.Minimums:
		return []design.Sentence{design.Say("web.debt.answer.minimums", design.Figure("amount", design.AmountText(a.Monthly), design.Plain)), ending(a)}
	case debt.Never:
		never := design.Figure("never", i18n.T(ctx, "web.debt.answer.never.word"), design.Bad)
		first := design.Say("web.debt.answer.never", monthly(a), never)
		if a.Debt != "" {
			first = design.Say("web.debt.answer.never.one", monthly(a), name, never)
		}
		return []design.Sentence{first, design.Say("web.debt.answer.needed", design.Word("needed", design.AmountText(a.Needed)))}
	case debt.NeedsRate:
		return []design.Sentence{design.Say("web.debt.answer.rate", name)}
	case debt.NeedsMinimum:
		return []design.Sentence{design.Say("web.debt.answer.minimum", name)}
	case debt.NeedsDetails:
		return []design.Sentence{design.Say("web.debt.answer.details")}
	case debt.NonePlanned:
		return []design.Sentence{design.Say("web.debt.answer.none", design.Figure("amount", design.AmountText(a.Owed.Amount), design.Plain))}
	case debt.Nothing:
		return []design.Sentence{design.Say("web.debt.answer.nothing", design.Figure("nothing", i18n.T(ctx, "web.debt.answer.nothing.word"), design.Good))}
	case debt.Unknown:
		return []design.Sentence{design.Say("web.debt.answer.unknown", name)}
	}
	return nil
}

// payment names the next payment. Without a payment day it is due some time this month.
func payment(ctx context.Context, key string, page debt.Page) design.Sentence {
	next := page.Answer.Next
	parts := []design.Part{design.Figure("amount", design.AmountText(next.Amount), design.Plain), design.Figure("debt", next.Name, design.Plain)}
	if next.Day.IsZero() {
		return design.Say(key+".month", parts...)
	}
	return design.Say(key, append(parts, design.Word("day", design.Day(ctx, next.Day, page.Today)))...)
}

// ending says when the last debt is gone, and whether it speaks of some debts only.
func ending(a debt.Answer) design.Sentence {
	key := "web.debt.answer.end"
	if a.Case == debt.Minimums {
		key += ".minimums"
	}
	if a.Others {
		key += ".some"
	}
	return design.SayCount(key, a.Count, monthly(a), month(a.Done))
}

func monthly(a debt.Answer) design.Part {
	return design.Word("monthly", design.AmountText(a.Monthly))
}

func month(day time.Time) design.Part {
	return design.Figure("month", design.Month(day), design.Plain)
}

func attention(c debt.Concern) design.Attention {
	name := design.Word("debt", c.Debt)
	out := design.Attention{ID: string(c.Kind) + "-" + c.AccountID, Tone: design.Watch}
	act := func(what, href string) widgets.Action {
		return widgets.Action{ID: what, Label: kit.Msg("web.debt.act." + what), Href: href}
	}
	switch c.Kind {
	case debt.Grows:
		out.Tone, out.Action = design.Bad, act("change", editHref(c.AccountID))
		out.Text = design.Say("web.debt.need.grows", name, design.Word("minimum", design.AmountText(c.Minimum)), design.Word("interest", design.AmountText(c.Interest)))
	case debt.NoRate:
		out.Text, out.Action = design.Say("web.debt.need.rate", name), act("rate", editHref(c.AccountID))
	case debt.NoMinimum:
		out.Text, out.Action = design.Say("web.debt.need.minimum", name), act("minimum", editHref(c.AccountID))
	case debt.NoExchange:
		out.Text, out.Action = design.Say("web.debt.need.exchange", name, design.Word("currency", c.Currency)), act("exchange", ratesHref)
	}
	return out
}

// span writes a length of time: "4 years and 3 months".
func span(ctx context.Context, s debt.Span) string {
	years := i18n.Plural(ctx, "web.debt.span.years", float64(s.Years), i18n.Int("count", s.Years))
	months := i18n.Plural(ctx, "web.debt.span.months", float64(s.Months), i18n.Int("count", s.Months))
	switch {
	case s.Years == 0:
		return months
	case s.Months == 0:
		return years
	}
	return i18n.T(ctx, "web.debt.span.both", i18n.Str("years", years), i18n.Str("months", months))
}
