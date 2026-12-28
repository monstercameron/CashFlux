// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func amount(name string, m money.Money) i18n.Arg { return i18n.Str(name, design.AmountText(m)) }

func bold(name string, m money.Money) design.Part {
	return design.Figure(name, design.AmountText(m), design.Plain)
}

func (p *page) opening(ctx context.Context, s sheet) *design.Opening {
	answer := s.answer(ctx)
	if len(answer) == 0 {
		return nil
	}
	if missing := s.Opening.Missing; len(missing) > 0 {
		answer = append(answer, design.Say("web.allocate.answer.partial", design.Word("currencies", strings.Join(missing, i18n.T(ctx, "web.allocate.sep")))))
	}
	out := &design.Opening{Answer: answer}
	if s.UnlinkedGoals != nil && s.UnlinkedGoals.IsPositive() {
		out.Answer = append(out.Answer, design.Say("web.allocate.answer.unlinked",
			design.Link("amount", design.AmountText(*s.UnlinkedGoals), "/goals?group=account")))
	}
	if s.Step != nil && s.Step.Ask && s.CanEdit {
		out.Answer = append(out.Answer, design.Say("web.allocate.answer.question"))
		out.Links = []widgets.Action{{ID: "question", Label: kit.Msg("web.allocate.answer.toQuestion"), Href: "/plan?open=" + url.QueryEscape(s.Step.Kind)}}
	}
	// Where the answer already says what goals lack, the notice would say it again.
	if s.Concern != nil && (s.Concern.Kind != allocation.ConcernGoals || s.Short == nil) {
		out.Attention = []design.Attention{p.concern(ctx, s)}
	}
	return out
}

// answer says how much is free and what comes first. For an amount somebody typed it says where that
// goes.
func (s sheet) answer(ctx context.Context) []design.Sentence {
	first, second := s.Opening.First, s.Opening.Second
	switch s.Opening.Case {
	case allocation.CaseLeftOut:
		if len(s.Opening.Missing) > 0 {
			for _, l := range s.LeftOut {
				if l.Why == allocation.Chosen {
					return []design.Sentence{design.Say("web.allocate.answer.leftOut")}
				}
			}
			return []design.Sentence{design.Say("web.allocate.answer.leftOutRates")}
		}
		return []design.Sentence{design.Say("web.allocate.answer.leftOut")}
	case allocation.CaseNone:
		return []design.Sentence{design.Say("web.allocate.answer.none", bold("amount", *s.Amount))}
	case allocation.CaseNext:
		if s.Source == nil {
			return []design.Sentence{s.next(ctx, *first)}
		}
		return append(s.nothing(), design.Say("web.allocate.answer.later", design.Word("place", first.Name)))
	}
	if s.look.amount == "" && first != nil {
		return s.free(first.Name)
	}
	switch s.Opening.Case {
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

// free says what Home says can be spent, and how much of it the page shares out when that is less.
func (s sheet) free(first string) []design.Sentence {
	out := []design.Sentence{design.Say("web.allocate.answer.free", bold("amount", s.Spendable), design.Word("place", first))}
	if s.Available != s.Spendable {
		key := "web.allocate.answer.partFree"
		if s.Available.Currency != s.Spendable.Currency {
			key = "web.allocate.answer.otherMoney" // the two cannot be compared
		}
		out = append(out, design.Say(key, design.Word("amount", design.AmountText(s.Available)), design.Word("account", s.from().Name)))
	}
	return out
}

// nothing says why there is nothing to share out.
func (s sheet) nothing() []design.Sentence {
	if s.Short != nil {
		return []design.Sentence{design.Say("web.allocate.answer.short."+string(s.Short.Kind), bold("amount", s.Short.Amount))}
	}
	if s.Spendable.IsPositive() {
		return []design.Sentence{design.Say("web.allocate.answer.elsewhere", bold("amount", s.Spendable), design.Word("account", s.from().Name))}
	}
	return []design.Sentence{design.Say("web.allocate.answer.nothing")}
}

func (s sheet) withRest(answer design.Sentence) []design.Sentence {
	if s.Rest.IsZero() {
		return []design.Sentence{answer}
	}
	return []design.Sentence{answer, design.Say("web.allocate.answer.rest", design.Word("rest", design.AmountText(s.Rest)))}
}

// next says which place comes first while there is no money to share out.
func (s sheet) next(ctx context.Context, first allocation.Place) design.Sentence {
	name := design.Word("place", first.Name)
	switch {
	case first.Kind == allocation.Goal && first.Lacks != nil && !first.Day.IsZero():
		return design.Say(design.Passed("web.allocate.answer.next.goal", first.Day, s.Today), name, bold("lacks", *first.Lacks), design.Word("day", design.Day(ctx, first.Day, s.Today)))
	case first.Kind == allocation.Goal && first.Lacks != nil:
		return design.Say("web.allocate.answer.next.goalOpen", name, bold("lacks", *first.Lacks))
	case first.Overdrawn != nil:
		return design.Say("web.allocate.answer.next.overdrawn", name, design.Figure("amount", design.AmountText(*first.Overdrawn), design.Bad))
	case first.Rate == nil:
		return design.Say("web.allocate.answer.next.plain", name)
	case first.Kind == allocation.Debt:
		return design.Say("web.allocate.answer.next.debt", name, design.Figure("rate", design.RateText(*first.Rate), design.Plain))
	}
	return design.Say("web.allocate.answer.next.save", name, design.Figure("rate", design.RateText(*first.Rate), design.Plain))
}

// one says that a single place gets it.
func one(first allocation.Place) design.Sentence {
	name, gets := design.Word("place", first.Name), bold("amount", *first.Gets)
	switch {
	case first.Does == allocation.Stay && first.Rate != nil:
		return design.Say("web.allocate.answer.one.stay", name, gets, design.Word("rate", design.RateText(*first.Rate)))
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
		if s.CanEdit {
			out.Action = widgets.Action{ID: "aside", Label: kit.Msg("web.allocate.act.aside"), Href: "/goals?open=aside"}
		}
		return out
	case allocation.ConcernShort:
		out.Text = design.Say("web.allocate.need.short", design.Word("account", s.Source.Name), design.Word("free", design.AmountText(s.Source.Free)), part)
	case allocation.ConcernSpoken:
		out.Text = spokenFor(c, design.Word("day", design.Day(ctx, c.Until, s.Today)))
	case allocation.ConcernKeep:
		out.Text = design.Say("web.allocate.need.keep", part)
		if s.Keep != nil {
			out.Text = design.Say("web.allocate.need.keepSome", part, design.Word("keep", design.AmountText(*s.Keep)))
		}
	}
	if c.Use != nil {
		out.Action = widgets.Action{ID: "use", Label: kit.Msg("web.allocate.act.use", amount("amount", *c.Use)), OnClick: func() { p.use(c) }}
	}
	return out
}

// spokenFor says who needs the money. What only moves to savings is no money for bills.
func spokenFor(c allocation.Concern, day design.Part) design.Sentence {
	if c.Savings == nil {
		return design.Say("web.allocate.need.spoken", design.Word("amount", design.AmountText(c.Amount)), day)
	}
	savings := design.Word("savings", design.AmountText(*c.Savings))
	needed, err := c.Spent()
	if err != nil || !needed.IsPositive() {
		return design.Say("web.allocate.need.savings", savings, day)
	}
	return design.Say("web.allocate.need.spokenSavings", design.Word("amount", design.AmountText(needed)), savings, day)
}

// use asks for the amount that a concern suggests, and drops what was chosen for places when it was not
// worked out with that.
func (p *page) use(c allocation.Concern) {
	words := map[string]string{amountKey: written(*c.Use)}
	if c.Anew {
		words[fixedKey], words[tryKey] = "", ""
	}
	p.put(words)
}
