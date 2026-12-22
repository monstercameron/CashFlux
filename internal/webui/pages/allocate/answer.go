// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// percent writes a rate as people know it, "22" or "6.875", followed by the sign.
func percent(r money.Rate) string {
	parts, err := r.Of(100_0000, money.RoundHalfAwayFromZero)
	if err != nil {
		return ""
	}
	return strings.TrimRight(strings.TrimRight(money.FormatMinor(parts, 4), "0"), ".") + "%"
}

func amount(name string, m money.Money) i18n.Arg { return i18n.Str(name, design.AmountText(m)) }

func bold(name string, m money.Money) design.Part {
	return design.Figure(name, design.AmountText(m), design.Plain)
}

func (p *page) opening(ctx context.Context, s sheet) *design.Opening {
	answer := s.answer(ctx)
	if len(answer) == 0 {
		return nil
	}
	if missing := s.Opening.Missing; len(missing) > 0 && s.Opening.Case != allocation.CaseLeftOut {
		answer = append(answer, design.Say("web.allocate.answer.partial", design.Word("currencies", strings.Join(missing, ", "))))
	}
	out := &design.Opening{Answer: answer, Links: []widgets.Action{{ID: "ask", Label: kit.Msg("web.allocate.ask"), Href: "/assistant?about=allocate"}}}
	if s.Step != nil && s.Step.Ask && s.CanEdit {
		out.Answer = append(out.Answer, design.Say("web.allocate.answer.question"))
		out.Links = append([]widgets.Action{{ID: "question", Label: kit.Msg("web.allocate.answer.toQuestion"), Href: "/plan?open=" + url.QueryEscape(s.Step.Kind)}}, out.Links...)
	}
	if s.Concern != nil {
		out.Attention = []design.Attention{p.concern(ctx, s)}
	}
	return out
}

// answer says where the money goes, in one sentence and what is left in another.
func (s sheet) answer(ctx context.Context) []design.Sentence {
	first, second := s.Opening.First, s.Opening.Second
	switch s.Opening.Case {
	case allocation.CaseLeftOut:
		return []design.Sentence{design.Say("web.allocate.answer.leftOut")}
	case allocation.CaseNone:
		return []design.Sentence{design.Say("web.allocate.answer.none", bold("amount", *s.Amount))}
	case allocation.CaseNext:
		return []design.Sentence{s.next(ctx, *first)}
	case allocation.CaseOne:
		return s.withRest(one(*first))
	case allocation.CaseTwo:
		return s.withRest(design.Say("web.allocate.answer.two", design.Word("first", first.Name), bold("part", *first.Gets),
			design.Word("amount", design.AmountText(*s.Amount)), design.Word("second", second.Name), design.Word("other", design.AmountText(*second.Gets))))
	case allocation.CaseMany:
		return s.withRest(design.SayCount("web.allocate.answer.many", s.Opening.More, design.Word("first", first.Name), bold("part", *first.Gets),
			design.Word("amount", design.AmountText(*s.Amount))))
	}
	return nil
}

func (s sheet) withRest(answer design.Sentence) []design.Sentence {
	if s.Rest.IsZero() {
		return []design.Sentence{answer}
	}
	return []design.Sentence{answer, design.Say("web.allocate.answer.rest", design.Word("rest", design.AmountText(s.Rest)))}
}

// next says which place comes first while there is no amount.
func (s sheet) next(ctx context.Context, first allocation.Place) design.Sentence {
	name := design.Word("place", first.Name)
	switch {
	case first.Kind == allocation.Goal && first.Lacks != nil && !first.Day.IsZero():
		return design.Say("web.allocate.answer.next.goal", name, bold("lacks", *first.Lacks), design.Word("day", design.Day(ctx, first.Day, s.Today)))
	case first.Kind == allocation.Goal && first.Lacks != nil:
		return design.Say("web.allocate.answer.next.goalOpen", name, bold("lacks", *first.Lacks))
	case first.Rate == nil:
		return design.Say("web.allocate.answer.next.plain", name)
	case first.Kind == allocation.Debt:
		return design.Say("web.allocate.answer.next.debt", name, design.Figure("rate", percent(*first.Rate), design.Plain))
	}
	return design.Say("web.allocate.answer.next.save", name, design.Figure("rate", percent(*first.Rate), design.Plain))
}

// one says that a single place gets it.
func one(first allocation.Place) design.Sentence {
	name, gets := design.Word("place", first.Name), bold("amount", *first.Gets)
	switch {
	case first.Does == allocation.Stay && first.Rate != nil:
		return design.Say("web.allocate.answer.one.stay", name, gets, design.Word("rate", percent(*first.Rate)))
	case first.Does == allocation.Stay:
		return design.Say("web.allocate.answer.one.stayPlain", name, gets)
	case first.Kind == allocation.Debt:
		return design.Say("web.allocate.answer.one.debt", name, gets)
	case first.Kind == allocation.Goal:
		return design.Say("web.allocate.answer.one.goal", name, gets)
	}
	return design.Say("web.allocate.answer.one.save", name, gets)
}

// concern is the one thing to know before sharing out, with the way out of it.
func (p *page) concern(ctx context.Context, s sheet) design.Attention {
	c := *s.Concern
	out := design.Attention{ID: string(c.Kind), Tone: design.Watch}
	part := design.Word("amount", design.AmountText(c.Amount))
	switch c.Kind {
	case allocation.ConcernGoals:
		out.Text = design.Say("web.allocate.need.goals", part)
		out.Action = widgets.Action{ID: "aside", Label: kit.Msg("web.allocate.act.aside"), Href: "/goals?open=aside"}
		return out
	case allocation.ConcernShort:
		out.Text = design.Say("web.allocate.need.short", design.Word("account", s.Source.Name), design.Word("free", design.AmountText(s.Source.Free)), part)
	case allocation.ConcernSpoken:
		out.Text = design.Say("web.allocate.need.spoken", part, design.Word("day", design.Day(ctx, c.Until, s.Today)))
	case allocation.ConcernKeep:
		out.Text = design.Say("web.allocate.need.keep", part)
		if s.Keep != nil {
			out.Text = design.Say("web.allocate.need.keepSome", part, design.Word("keep", design.AmountText(*s.Keep)))
		}
	}
	if c.Use != nil {
		out.Action = widgets.Action{ID: "use", Label: kit.Msg("web.allocate.act.use", amount("amount", *c.Use)), OnClick: func() { p.use(*c.Use) }}
	}
	return out
}

func (p *page) use(m money.Money) {
	p.rc.SetQuery(amountKey, written(m), router.WithScroll(false))
}
