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

// opening says when the debts are gone, then what to pay until then. Only a payment that is late and a debt that
// grows are worth a word before the plan. The other concerns are said on the row of their debt.
func opening(ctx context.Context, page debt.Page) *design.Opening {
	out := &design.Opening{Answer: answer(ctx, page)}
	for _, late := range page.Late {
		out.Attention = append(out.Attention, design.LateAttention(ctx, latePayment(late), page.Today, page.CanEdit, ""))
	}
	if page.CanEdit {
		for _, concern := range page.Concerns {
			if concern.Kind == debt.Grows {
				out.Attention = append(out.Attention, attention(ctx, concern, nil, ""))
			}
		}
	}
	return out
}

func latePayment(late debt.Late) design.LatePayment {
	return design.LatePayment{BillID: late.BillID, ToDebt: late.ToDebt, Name: late.Name, Day: late.Day, Amount: late.Amount}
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

// payment names the next payment, to be made by its day, which can have passed. Without one it is due some time
// this month.
func payment(ctx context.Context, key string, page debt.Page) design.Sentence {
	next := page.Answer.Next
	parts := []design.Part{design.Word("amount", design.AmountText(next.ToPay())), design.Word("debt", next.Name)}
	if next.Day.IsZero() {
		return design.Say(key+".month", parts...)
	}
	if next.Day.Equal(page.Today) {
		return design.Say(key+".today", parts...)
	}
	if next.Passed(page.Today) {
		key += ".passed"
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

// moreText says from when on a debt gets the money of others.
func moreText(ctx context.Context, more *debt.Handover) string {
	month := i18n.Str("month", design.Month(more.From))
	switch of := more.Of; len(of) {
	case 1:
		return i18n.T(ctx, "web.debt.row.more", month, design.Named("debt", of[0]))
	case 2:
		return design.Joined(i18n.T(ctx, "web.debt.row.more.two", month, design.Named("debt", of[0]), design.Named("other", of[1])), of[1])
	}
	return i18n.Plural(ctx, "web.debt.row.more.many", float64(len(more.Of)), month, design.Count("count", len(more.Of)))
}

// attention is one concern with the way to settle it. more is given in the drawer of the debt only: at
// the top of the page it would come and go while another amount is tried, and move what is below it.
// prefix separates drawer alert IDs from page alert IDs so both can be open at once.
func attention(ctx context.Context, c debt.Concern, more *debt.Handover, prefix string) design.Attention {
	name := design.Word("debt", c.Debt)
	out := design.Attention{ID: prefix + string(c.Kind) + "-" + c.AccountID, Tone: design.Watch}
	act := func(what, href string) widgets.Action {
		return widgets.Action{ID: prefix + what + "-" + c.AccountID, Label: kit.Msg("web.debt.act." + what), Href: href}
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
	case debt.NoRate:
		out.Text = design.Say("web.debt.need.noRate", name)
		out.Action = act("rate", editHref(c.AccountID))
	case debt.NoMinimum:
		out.Text = design.Say("web.debt.need.noMinimum", name)
		out.Action = act("minimum", editHref(c.AccountID))
	case debt.NoExchange:
		out.Text = design.Say("web.debt.need.noExchange", name, design.Word("currency", c.Currency))
		out.Action = act("exchange", ratesHref)
	}
	return out
}

// span writes a length of time: "4 years and 3 months".
func span(ctx context.Context, s debt.Span) string {
	years := i18n.Plural(ctx, "web.debt.span.years", float64(s.Years), design.Count("count", s.Years))
	months := i18n.Plural(ctx, "web.debt.span.months", float64(s.Months), design.Count("count", s.Months))
	switch {
	case s.Years == 0:
		return months
	case s.Months == 0:
		return years
	}
	return i18n.T(ctx, "web.debt.span.both", i18n.Str("years", years), i18n.Str("months", months))
}
