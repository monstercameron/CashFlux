// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// shape is what decides the parts and buttons of a step. Amounts inside them change in place.
type shape struct {
	kind    fixplan.StepKind
	state   fixplan.State
	answer  fixplan.Answer
	lack    fixplan.LackKind
	account string
	goal    string
	short   string
	debts   bool
	limits  bool
	canEdit bool
	// asks and of are the number of a question and how many there are to answer in a row.
	asks, of int
}

func shapeOf(s fixplan.Step, canEdit bool) shape {
	out := shape{kind: s.Kind, state: s.State, answer: s.Answer, debts: len(s.Debts) > 0, limits: s.Limits != nil, canEdit: canEdit}
	if s.Lack != nil {
		out.lack, out.account = s.Lack.Kind, s.Lack.AccountID
	}
	if s.Savings != nil {
		out.goal = s.Savings.GoalID
		if s.Savings.Short != nil {
			out.short = design.AmountText(*s.Savings.Short)
		}
	}
	return out
}

func current(p fixplan.Page) fixplan.Step {
	if p.Now < len(p.Steps) {
		return p.Steps[p.Now]
	}
	return fixplan.Step{}
}

// now is the step to do now, or its question.
func (p *plan) now(ctx context.Context, page rx.Getter[fixplan.Page]) h.Node {
	step := func(t *rx.Track) fixplan.Step { return current(page(t)) }
	return h.Key(func(t *rx.Track) shape {
		s := shapeOf(step(t), page(t).CanEdit)
		if s.state == fixplan.Ask {
			s.asks, s.of = 1, page(t).Questions
		}
		return s
	}, func(ctx context.Context, s shape) h.Node {
		language := design.Tongue(ctx)
		title := kit.Fn(func(t *rx.Track) string { language(t); return stepTitle(ctx, step(t)) })
		over := kit.Msg("web.fixplan.is.now")
		if s.state == fixplan.Ask {
			title = kit.Msg("web.fixplan.ask." + string(s.kind))
			over = kit.Fn(func(t *rx.Track) string { language(t); return question(ctx, s.asks, s.of) })
		}
		return design.Panel(ctx, widgets.PanelOpts{
			Common: kit.Common{ID: "step", Size: kit.SizeLg, Attrs: []h.Item{h.TabIndex(-1), h.OnMount(p.follow(ctx))}},
			Title:  title, Subtitle: over, HeadingLevel: 2, Variant: widgets.PanelRaised,
			Body: func(ctx context.Context) h.Node {
				main, aside := p.parts(ctx, s, step)
				main = append(main, func(ctx context.Context) h.Node { return p.lately(ctx, page) })
				if len(aside) == 0 {
					return stacked(main)(ctx)
				}
				return design.Beside(ctx, stacked(main), stacked(aside))
			},
		})
	})
}

func stacked(items []part) part {
	return func(ctx context.Context) h.Node { return widgets.Stack(ctx, widgets.StackOpts{Items: items}) }
}

// question numbers a question among those to answer in a row.
func question(ctx context.Context, number, of int) string {
	if of < 2 {
		return i18n.T(ctx, "web.fixplan.is.ask")
	}
	return i18n.T(ctx, "web.fixplan.is.askOf", i18n.Int("number", number), design.Count("count", of))
}

// follow gives the focus to a step that came because of an answer, and keeps the path above it in
// view, which has moved on. On a phone the focus alone scrolls the path away.
func (p *plan) follow(ctx context.Context) func(context.Context, *h.ElRef) {
	return func(_ context.Context, panel *h.ElRef) {
		p.card.Store(panel)
		if p.answered.Swap(false) {
			rx.After(ctx, 0, func() {
				panel.Focus()
				p.way.Load().ScrollIntoView(h.ScrollOpts{Block: "nearest"})
			})
		}
	}
}

type part = func(context.Context) h.Node

// parts are what to do or to answer, and beside it what it rests on.
func (p *plan) parts(ctx context.Context, s shape, step rx.Getter[fixplan.Step]) (main, aside []part) {
	now := step(rx.Untracked())
	switch s.state {
	case fixplan.Ask:
		main = append(main, help(s.kind))
		if explained[s.kind] {
			aside = append(aside, prose("web.fixplan.why."+string(s.kind)))
		}
	case fixplan.FindOut:
		main = append(main, prose("web.fixplan.ask."+string(s.kind)+".find"))
	default:
		main = append(main, prose("web.fixplan.why."+string(s.kind)))
	}
	switch {
	case s.state == fixplan.FindOut || !hasEvidence(now):
	case s.kind == fixplan.Deductibles: // the cash is what one compares with to answer
		main = append(main, evidence(step, s.canEdit))
	default:
		aside = append(aside, evidence(step, s.canEdit))
	}
	if actions := p.ways(ctx, now, s.canEdit); len(actions) > 0 {
		main = append(main, func(ctx context.Context) h.Node { return buttons(ctx, actions) })
	}
	if s.canEdit && (s.state == fixplan.Ask || s.state == fixplan.FindOut) {
		main = append(main, p.answers(now, func() {}))
	}
	return main, aside
}

// explained are the questions that need a word of help.
var explained = map[fixplan.StepKind]bool{
	fixplan.Deductibles: true, fixplan.Match: true, fixplan.Quarter: true, fixplan.Fifteen: true,
}

func help(kind fixplan.StepKind) part {
	if explained[kind] {
		return prose("web.fixplan.ask." + string(kind) + ".help")
	}
	return prose("web.fixplan.why." + string(kind))
}

func prose(key string, args ...i18n.Arg) part {
	return func(ctx context.Context) h.Node { return h.P(ds.Prose, kit.Msg(key, args...).Node(ctx)) }
}

// answers offers what can be said about a step, but not what has been said already. A press is the
// answer.
func (p *plan) answers(step fixplan.Step, then func()) part {
	var offered []widgets.Action
	for _, answer := range step.Answers {
		if answer != step.Answer {
			offered = append(offered, widgets.Action{
				ID: "say-" + string(answer), Label: kit.Msg(answerKey(step.Kind, answer)), Variant: kit.Outline,
				OnClick: func() { p.say(step.Kind, answer, then) },
			})
		}
	}
	if step.Answer != fixplan.Open {
		offered = append(offered, widgets.Action{
			ID: "say-open", Label: kit.Msg("web.fixplan.say.open"), Variant: kit.Ghost,
			OnClick: func() { p.say(step.Kind, fixplan.Open, then) },
		})
	}
	return func(ctx context.Context) h.Node { return buttons(ctx, offered) }
}

// say answers a step on the page itself, where the next one then takes the focus.
func (p *plan) say(kind fixplan.StepKind, answer fixplan.Answer, then func()) {
	p.answered.Store(p.rc.PeekQuery(design.OpenKey) == "")
	p.answer(kind, answer, then)
}

// answerKey is the wording of an answer. Most questions are about something that takes years, where
// "No" would sound final.
func answerKey(kind fixplan.StepKind, answer fixplan.Answer) string {
	if answer == fixplan.No && kind != fixplan.Deductibles && kind != fixplan.Match {
		return "web.fixplan.say.notYet"
	}
	return "web.fixplan.say." + string(answer)
}

// buttons stand on one line, and on a phone below each other over the full width.
func buttons(ctx context.Context, actions []widgets.Action) h.Node {
	items := make([]part, len(actions))
	for i, a := range actions {
		items[i] = func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{Size: kit.SizeLg}, Label: a.Label, Href: a.Href, Variant: a.Variant, OnClick: a.OnClick})
		}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, FillNarrow: true, Gap: widgets.GapSM, Items: items})
}
