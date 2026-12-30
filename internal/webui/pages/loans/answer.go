// SPDX-License-Identifier: MIT

package loans

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (v *view) opening(ctx context.Context, page loans.Page) *design.Opening {
	o := &design.Opening{Answer: append(answer(ctx, page.Answer), nextRate(ctx, page.Answer.Next, page.Today)...)}
	for _, late := range page.Late {
		o.Attention = append(o.Attention, design.LateAttention(ctx, latePayment(late), page.Today, page.CanEdit, ""))
	}
	if page.Loan != nil && len(page.Loans)+len(page.PaidOff) > 1 {
		o.Links = append(o.Links, widgets.Action{ID: "all", Label: kit.Msg("web.loans.all"), OnClick: v.leave, Attrs: []h.Item{h.ID("all-loans"), h.Ref(v.allRef)}})
	}
	if page.Loan != nil && hasCourse(*page.Loan) {
		o.Links = append(o.Links, widgets.Action{ID: "details", Label: kit.Msg("web.loans.details"), OnClick: func() { v.rc.SetQuery(detailsKey, page.Loan.AccountID) }})
	}
	if !page.CanEdit {
		return o
	}
	if page.Loan != nil && (page.Answer.Case == loans.NeedsRate || page.Answer.Case == loans.NeedsPayment) {
		o.Links = append(o.Links, widgets.Action{ID: "add", Label: kit.Msg("web.loans.add"), Href: editLoan(page.Loan.AccountID)})
	}
	// The list tells of balances on the rows of their loans, and of several terms in one sentence, so that
	// the page begins with its picture and not with warnings.
	left := concerned(page, loans.LeftAtTerm)
	for _, concern := range page.Concerns {
		several := concern.Kind == loans.LeftAtTerm && len(left) > 1
		switch {
		case page.Loan == nil && (concern.Kind == loans.WrongBalance || concern.Kind == loans.OldBalance):
		case page.Loan == nil && several && concern.AccountID == left[0].AccountID:
			o.Attention = append(o.Attention, design.Attention{
				ID: string(concern.Kind), Tone: design.Watch, Text: design.SayCount("web.loans.need.left.many", len(left)),
				Action: widgets.Action{ID: "first", Label: kit.Msg("web.loans.act.first"), Href: seeLoan(concern.AccountID)},
			})
		case page.Loan == nil && several:
		default:
			o.Attention = append(o.Attention, attention(ctx, concern, page))
		}
	}
	return o
}

func latePayment(late loans.Late) design.LatePayment {
	return design.LatePayment{BillID: late.BillID, ToDebt: late.ToDebt, Name: late.Name, Day: late.Day, Amount: late.Amount}
}

// concerned are the concerns of one kind.
func concerned(page loans.Page, kind loans.ConcernKind) []loans.Concern {
	var out []loans.Concern
	for _, c := range page.Concerns {
		if c.Kind == kind {
			out = append(out, c)
		}
	}
	return out
}

// nextRate says that a new rate is known already, which the date above counts with.
func nextRate(ctx context.Context, next *loans.NextRate, today time.Time) []design.Sentence {
	if next == nil {
		return nil
	}
	parts := []design.Part{design.Word("day", design.Day(ctx, next.From, today)), design.Word("rate", design.RateText(next.Rate))}
	if next.Payment == nil {
		return say("web.loans.answer.nextRate", parts...)
	}
	return say("web.loans.answer.nextBoth", append(parts, design.Word("payment", design.AmountText(*next.Payment)))...)
}

// answer is about one loan or about all of them; the kernel says which.
func answer(ctx context.Context, a loans.Answer) []design.Sentence {
	loan, last := design.Word("loan", a.Loan), design.Figure("month", design.Month(a.Last), design.Plain)
	done := design.Figure("done", i18n.T(ctx, "web.loans.answer.done.word"), design.Good)
	switch a.Case {
	case loans.Ends:
		return withInterest(ctx, a, design.Say("web.loans.answer.ends", loan, last), "web.loans.answer.free",
			design.Say("web.loans.answer.costs", interest(a)))
	case loans.NeverEnds:
		never := design.Figure("never", i18n.T(ctx, "web.loans.answer.never.word"), design.Bad)
		why := design.Say("web.loans.answer.neverWhy", design.Word("interest", design.AmountText(a.MonthInterest)))
		if !a.Short.IsZero() {
			why = design.Say("web.loans.answer.neverLater", design.Word("month", design.Month(a.Short)), design.Word("interest", design.AmountText(a.MonthInterest)))
		}
		return []design.Sentence{design.Say("web.loans.answer.never", design.Word("payment", design.AmountText(a.Payment)), loan, never), why}
	case loans.NeedsRate:
		return say("web.loans.answer.needsRate", loan)
	case loans.NeedsPayment:
		return say("web.loans.answer.needsPayment", loan)
	case loans.PaidOff:
		return say("web.loans.answer.done", loan, done)
	case loans.NotStarted:
		if a.Loan == "" {
			if !a.Last.IsZero() {
				return say("web.loans.answer.allNotStarted", last)
			}
			return say("web.loans.answer.allNotStarted.soon")
		}
		if !a.Last.IsZero() {
			return say("web.loans.answer.notStarted", loan, last)
		}
		return say("web.loans.answer.notStarted.soon", loan)
	case loans.InFavor:
		return say("web.loans.answer.favor", loan, done, design.Word("amount", design.AmountText(a.Favor)))
	case loans.Unknown:
		return say("web.loans.answer.unknown", loan)
	case loans.AllEnd:
		return withInterest(ctx, a, design.Say("web.loans.answer.all", last), "web.loans.answer.all.free",
			design.SayCount("web.loans.answer.all.costs", a.Count, interest(a)))
	case loans.SomeEnd:
		some := design.SayCount("web.loans.answer.some", a.Count, design.Word("known", design.CountText(a.Known)), last)
		return withInterest(ctx, a, some, "web.loans.answer.all.free", design.Say("web.loans.answer.some.costs", interest(a)))
	case loans.NoneEnd:
		return say("web.loans.answer.none")
	case loans.AllPaidOff:
		return say("web.loans.answer.allDone", done)
	}
	return nil
}

func say(key string, parts ...design.Part) []design.Sentence {
	return []design.Sentence{design.Say(key, parts...)}
}

func interest(a loans.Answer) design.Part {
	return design.Figure("interest", design.Whole(a.Interest.Amount), design.Plain)
}

// withInterest goes on with what the loans cost until they end: nothing, an amount, or an amount that
// leaves out a currency without an exchange rate.
func withInterest(ctx context.Context, a loans.Answer, ends design.Sentence, free string, costs design.Sentence) []design.Sentence {
	switch {
	case !a.Interest.Complete():
		return []design.Sentence{ends, costs, design.Say("web.loans.answer.partial", design.Word("currencies", design.Listed(ctx, a.Interest.Missing)))}
	case !a.Interest.Amount.IsPositive():
		return []design.Sentence{ends, design.Say(free)}
	}
	return []design.Sentence{ends, costs}
}

// attention is one concern with the way to settle it. The words of the id keep two concerns about one
// loan apart.
func attention(ctx context.Context, c loans.Concern, page loans.Page) design.Attention {
	loan, amount := design.Word("loan", c.Loan), design.Word("amount", design.Whole(c.Amount))
	payment := design.Word("payment", design.AmountText(c.Payment))
	out := design.Attention{ID: string(c.Kind) + "-" + c.AccountID, Tone: design.Watch}
	act := func(id, href string) widgets.Action {
		return widgets.Action{ID: id + "-" + c.AccountID, Label: kit.Msg("web.loans.act." + id), Href: href}
	}
	switch c.Kind {
	case loans.StaysOpen:
		out.Tone, out.Text, out.Action = design.Bad, design.Say("web.loans.need.never", payment, loan), act("see", seeLoan(c.AccountID))
	case loans.WrongBalance:
		out.Text, out.Action = design.Say("web.loans.need.wrong", loan, amount), act("balance", confirmBalance(c.AccountID))
	case loans.LeftAtTerm:
		out.Text, out.Action = design.Say("web.loans.need.left", loan, design.Word("month", design.Month(c.Day)), amount), act("details", editLoan(c.AccountID))
	case loans.EndsEarly:
		out.Text, out.Action = design.Say("web.loans.need.early", loan, design.Word("span", span(ctx, c.Early)), payment), act("payment", editLoan(c.AccountID))
	case loans.OldBalance:
		out.Text, out.Action = design.Say("web.loans.need.old", loan, design.Word("day", design.Day(ctx, c.Day, page.Today))), act("balance", confirmBalance(c.AccountID))
		if c.Day.IsZero() {
			out.Text = design.Say("web.loans.need.unconfirmed", loan)
		}
	}
	return out
}

// span writes a length of time: "4 months", "2 years", "1 year and 6 months".
func span(ctx context.Context, s loans.Span) string {
	years := i18n.Plural(ctx, "web.loans.span.years", float64(s.Years), design.Count("count", s.Years))
	months := i18n.Plural(ctx, "web.loans.span.months", float64(s.Months), design.Count("count", s.Months))
	switch {
	case s.Years == 0:
		return months
	case s.Months == 0:
		return years
	}
	return i18n.T(ctx, "web.loans.span.both", i18n.Str("years", years), i18n.Str("months", months))
}
