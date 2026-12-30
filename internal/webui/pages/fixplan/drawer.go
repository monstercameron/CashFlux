// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *plan) close() { design.CloseDrawer(p.rc) }

func stepAt(p fixplan.Page, word string) (int, bool) {
	i := slices.IndexFunc(p.Steps, func(s fixplan.Step) bool { return string(s.Kind) == word })
	return i, i >= 0
}

// drawer opens on what the address names: a step of the plan, or the plans to choose from.
func (p *plan) drawer(ctx context.Context) h.Node {
	page := design.Field(p.data, func(page fixplan.Page) fixplan.Page { return page })
	tongue := design.Tongue(ctx)
	return design.Drawer(ctx, design.DrawerOpts{
		Key: rx.At(p.rc.Query, design.OpenKey), Ready: p.data.Ready, Close: p.close,
		Title: func(word string) kit.Text {
			return kit.Fn(func(t *rx.Track) string {
				tongue(t)
				if word == openPlans {
					return i18n.T(ctx, "web.fixplan.plan")
				}
				if i, ok := stepAt(page(t), word); ok {
					return stepTitle(ctx, page(t).Steps[i])
				}
				return i18n.T(ctx, "web.fixplan.title")
			})
		},
		Body: func(ctx context.Context, word string, close func()) h.Node {
			if word == openPlans {
				return design.Anew(ctx, page, nil, func(ctx context.Context, page fixplan.Page) h.Node { return p.plans(ctx, page, close) })
			}
			return p.record(ctx, page, word, close)
		},
	})
}

// opened is a step in its drawer.
type opened struct {
	fixplan.Step
	there, canEdit bool
	today          time.Time
}

// record says where one step stands, what it is good for, and what has been said about it.
func (p *plan) record(ctx context.Context, page rx.Getter[fixplan.Page], word string, close func()) h.Node {
	step := func(t *rx.Track) fixplan.Step {
		if i, ok := stepAt(page(t), word); ok {
			return page(t).Steps[i]
		}
		return fixplan.Step{}
	}
	return design.Anew(ctx, func(t *rx.Track) opened {
		_, ok := stepAt(page(t), word)
		return opened{step(t), ok, page(t).CanEdit, page(t).Today}
	}, nil, func(ctx context.Context, o opened) h.Node {
		if !o.there {
			return design.Gone(ctx, close)
		}
		first := o.Step
		record := design.RecordOpts{
			Answer:   func(t *rx.Track) []design.Sentence { return where(ctx, step(t), page(t)) },
			Sections: []design.Section{{Title: kit.Msg("web.fixplan.why"), Body: prose("web.fixplan.why." + word)}},
		}
		if ways := p.ways(ctx, first, o.canEdit); len(ways) > 0 {
			record.Main, record.Actions = &ways[0], ways[1:]
		}
		if first.Savings != nil || len(first.Debts) > 0 || first.Limits != nil || first.Kept != nil {
			record.Sections = append(record.Sections, design.Section{Title: kit.Msg(evidenceTitle(first)), Body: evidence(step, o.canEdit)})
		}
		if len(first.Answers) > 0 {
			record.Sections = append(record.Sections, design.Section{Title: kit.Msg("web.fixplan.your"), Body: func(ctx context.Context) h.Node {
				return p.said(ctx, o, close)
			}})
		}
		return design.Record(ctx, record)
	})
}

func evidenceTitle(step fixplan.Step) string {
	switch {
	case len(step.Debts) > 0:
		return "web.fixplan.debts"
	case step.Limits != nil:
		return "web.fixplan.limits"
	case step.Savings != nil && step.Kind != fixplan.Deductibles:
		return "web.fixplan.how"
	}
	return "web.fixplan.figures"
}

// where says where a step stands, whatever comes before it.
func where(ctx context.Context, step fixplan.Step, p fixplan.Page) []design.Sentence {
	s := newest(step.Savings)
	switch {
	case step.State == fixplan.Unknown:
		return missing(ctx, "web.fixplan.lack.", step, p)
	case step.State == fixplan.NoEnd:
		return []design.Sentence{design.Say("web.fixplan.where.noEnd")}
	case len(step.Answers) > 0:
		return []design.Sentence{design.Say("web.fixplan.ask." + string(step.Kind))}
	case s.Short != nil && s.Target != nil:
		return []design.Sentence{
			whereHave(ctx, s.Cash),
			design.Say("web.fixplan.where."+string(step.Kind), figure("amount", *s.Short), design.Word("target", design.AmountText(*s.Target))),
		}
	case step.Savings != nil:
		return []design.Sentence{whereHave(ctx, s.Cash), design.Say("web.fixplan.where.enough")}
	case len(step.Debts) == 0:
		return []design.Sentence{design.Say("web.fixplan.debts.none")}
	}
	first := step.Debts[0]
	if first.Overdrawn {
		return []design.Sentence{design.Say("web.fixplan.answer.overdrawn", design.Word("account", first.Name), design.Figure("amount", design.AmountText(first.Owed), design.Bad))}
	}
	return []design.Sentence{design.Say("web.fixplan.where.debt", figure("amount", first.Owed), design.Word("account", first.Name))}
}

func whereHave(ctx context.Context, cash kernel.Total) design.Sentence {
	if len(cash.Missing) > 0 {
		return design.Say("web.fixplan.where.have.missing", figure("amount", cash.Amount), design.Word("currencies", design.Listed(ctx, cash.Missing)))
	}
	return design.Say("web.fixplan.where.have", figure("amount", cash.Amount))
}

// said is what has been said about a step, and what could be said instead.
func (p *plan) said(ctx context.Context, step opened, close func()) h.Node {
	text := i18n.T(ctx, "web.fixplan.your.none")
	if step.Answer != fixplan.Open {
		text = i18n.T(ctx, answerKey(step.Kind, step.Answer))
		if !step.Answered.IsZero() {
			text = i18n.T(ctx, "web.fixplan.your.since", i18n.Str("answer", text), i18n.Str("day", design.Day(ctx, step.Answered, step.today)))
		}
	}
	items := []h.Item{}
	if explained[step.Kind] {
		items = append(items, help(step.Kind)(ctx))
	}
	items = append(items, h.P(ds.Prose, h.T(text)))
	if step.canEdit {
		items = append(items, p.answers(step.Step, close)(ctx))
	}
	return h.Fragment(items...)
}

// plans offers the known plans, each with what it would begin with.
func (p *plan) plans(ctx context.Context, page fixplan.Page, close func()) h.Node {
	chosen := design.RememberedChoice(ctx, "plan", string(page.Plan))
	options := make([]kit.Option, len(page.Plans))
	for i, choice := range page.Plans {
		about := kit.Msg("web.fixplan.plans." + string(choice.Plan) + ".finished")
		if choice.First != nil {
			about = kit.Msg("web.fixplan.plans."+string(choice.Plan)+".about", i18n.Str("step", beginning(ctx, *choice.First)))
		}
		options[i] = kit.Option{Value: string(choice.Plan), Label: kit.Msg("web.fixplan.plans." + string(choice.Plan)), Description: about}
	}
	items := []part{func(ctx context.Context) h.Node {
		return kit.RadioGroup(ctx, kit.RadioGroupOpts{
			Common: kit.Common{Disabled: rx.Const(!page.CanEdit)}, Legend: kit.Msg("web.fixplan.plans"), Value: chosen, Options: options, Layout: kit.RadioCards,
		})
	}}
	if page.CanEdit {
		items = append(items, func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.fixplan.plans.use"), Busy: p.do.IsBusy, OnClick: func() {
				p.do.Run(design.RunOpts{
					Do: func(ctx context.Context) (kernel.Receipt, error) {
						return p.area.Choose(ctx, fixplan.PlanKind(chosen.Peek()))
					},
					Done: kit.Msg("web.fixplan.plans.used"), Then: func(kernel.Receipt) { p.last.Set(nil); close() },
				})
			}}))
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: items})
}

// beginning names a step by the account it is about, when it is about one.
func beginning(ctx context.Context, step fixplan.Step) string {
	if len(step.Debts) > 0 {
		return i18n.T(ctx, "web.fixplan.plans.payOff", design.Named("account", step.Debts[0].Name))
	}
	return stepTitle(ctx, step)
}
