// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opening says when the debts are gone, then what to pay until then. Only a debt that grows is worth
// a word before the plan. The other concerns are said on the row of their debt.
func opening(ctx context.Context, page debt.Page) *design.Opening {
	out := &design.Opening{Answer: answer(ctx, page)}
	if page.CanEdit {
		for _, concern := range page.Concerns {
			if concern.Kind == debt.Grows {
				out.Attention = append(out.Attention, attention(ctx, concern, moreFor(page, concern.AccountID)))
			}
		}
	}
	return out
}

func answer(ctx context.Context, page debt.Page) []design.Sentence {
	a := page.Answer
	name, monthly := design.Word("debt", a.Debt), design.Word("monthly", design.AmountText(a.Monthly))
	never := design.Figure("never", i18n.T(ctx, "web.debt.answer.never.word"), design.Bad)
	switch a.Case {
	case debt.Pay, debt.PayOff, debt.Minimums:
		out := []design.Sentence{ending(a)}
		if a.Case != debt.Minimums {
			out = append(out, payment(ctx, "web.debt.answer."+string(a.Case), page))
		}
		return append(append(out, design.Say("web.debt.answer.keep", monthly)), onlyMinimums(a, never, "web.debt.answer.minimums.never")...)
	case debt.One:
		return append([]design.Sentence{
			design.Say("web.debt.answer.end.one", design.Word("debt", a.Next.Name), month(a.Done)),
			payment(ctx, "web.debt.answer.one", page), design.Say("web.debt.answer.keep.one", monthly),
		}, onlyMinimums(a, never, "web.debt.answer.minimums.never.one")...)
	case debt.Never:
		first := design.Say("web.debt.answer.never", monthly, never)
		if a.Debt != "" {
			first = design.Say("web.debt.answer.never.one", monthly, name, never)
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
	parts := []design.Part{design.Word("amount", design.AmountText(next.Amount)), design.Word("debt", next.Name)}
	if next.Day.IsZero() {
		return design.Say(key+".month", parts...)
	}
	return design.Say(key, append(parts, design.Word("day", design.Day(ctx, next.Day, page.Today)))...)
}

// ending says when the last debt is gone, and whether it speaks of some debts only.
func ending(a debt.Answer) design.Sentence {
	key := "web.debt.answer.end"
	if a.Others {
		key += ".some"
	}
	return design.SayCount(key, a.Count, month(a.Done))
}

// onlyMinimums warns that paying each debt its own minimum and nothing else leads nowhere.
func onlyMinimums(a debt.Answer, never design.Part, key string) []design.Sentence {
	if a.MinimumsOnly.Ends {
		return nil
	}
	return []design.Sentence{design.Say(key, never)}
}

func month(day time.Time) design.Part {
	return design.Figure("month", design.Month(day), design.Plain)
}

// moreFor is what a debt gets later in the saved plan. The rows are those of a plan that is tried.
func moreFor(page debt.Page, accountID string) *debt.Handover {
	for _, r := range page.Planned.Rows {
		if r.AccountID == accountID && !page.Trying {
			return r.More
		}
	}
	return nil
}

// moreText says from when on a debt gets the money of others.
func moreText(ctx context.Context, more *debt.Handover) string {
	month := i18n.Str("month", design.Month(more.From))
	switch of := more.Of; len(of) {
	case 1:
		return i18n.T(ctx, "web.debt.row.more", month, i18n.Str("debt", of[0]))
	case 2:
		return i18n.T(ctx, "web.debt.row.more.two", month, i18n.Str("debt", of[0]), i18n.Str("other", of[1]))
	}
	return i18n.Plural(ctx, "web.debt.row.more.many", float64(len(more.Of)), month, i18n.Int("count", len(more.Of)))
}

func attention(ctx context.Context, c debt.Concern, more *debt.Handover) design.Attention {
	name := design.Word("debt", c.Debt)
	out := design.Attention{ID: string(c.Kind) + "-" + c.AccountID, Tone: design.Watch}
	act := func(what, href string) widgets.Action {
		return widgets.Action{ID: what, Label: kit.Msg("web.debt.act." + what), Href: href}
	}
	switch c.Kind {
	case debt.Grows:
		out.Tone, out.Action = design.Bad, act("change", editHref(c.AccountID))
		out.Text = design.Say("web.debt.need.grows", name, design.Word("minimum", design.AmountText(c.Minimum)), design.Word("interest", design.AmountText(c.Interest)))
		if more != nil {
			out.Text.Key = "web.debt.need.grows.more"
			out.Text.Parts = append(out.Text.Parts, design.Word("more", moreText(ctx, more)))
		}
	case debt.WrongBalance:
		out.Text = design.Say("web.debt.need.wrong", name, design.Word("amount", design.Whole(c.Amount)))
		out.Action = act("balance", confirmHref(c.AccountID))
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
