// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// pause is the form for letting a goal wait.
type pause struct{ Until time.Time }

func (p *page) pausing(ctx context.Context, open record) h.Node {
	g, until := open.goal, rx.New(open.goal.PausedUntil)
	return design.Editor(ctx, design.EditorOpts[pause]{
		Initial: pause{g.PausedUntil}, Stored: true, Close: p.done(open.panel), SaveLabel: kit.Msg("web.goals.pause"),
		Saved: kit.Fn(func(t *rx.Track) string {
			return i18n.T(ctx, "web.goals.pause.done", with("goal", g.Name), with("day", design.Day(ctx, until.Get(t), g.Today)))
		}),
		Save: func(ctx context.Context, d pause) (kernel.Receipt, error) {
			until.Set(d.Until)
			return p.area.Pause(ctx, g.ID, d.Until)
		},
		Fields: func(m *validate.TypedForm[pause]) []widgets.FormField[pause] {
			return []widgets.FormField[pause]{design.DayInput(m, widgets.Field{Name: "until", Label: kit.Msg("web.goals.pause.day"), Required: true},
				func(d pause) time.Time { return d.Until }, func(d *pause, v time.Time) { d.Until = v })}
		},
		Says: func(ctx context.Context, d pause) ([]design.Sentence, error) {
			if d.Until.IsZero() {
				return nil, nil
			}
			o, err := p.area.Outcome(ctx, goals.OutcomeAsk{GoalID: g.ID, PausedUntil: d.Until})
			if err == nil && o.Kind == goals.Later {
				return []design.Sentence{design.Say("web.goals.pause.cost", design.Word("month", monthOf(o.Finish)), design.Word("before", monthOf(o.Before)))}, nil
			}
			return outcome(o), err
		},
	})
}

// plan is what a goal gets each month.
type plan struct{ Monthly *money.Money }

// trying shows when a goal would be reached with another amount a month, and saves that amount.
// For a debt goal that bills already pay each month, the box asks for the extra amount on top of
// those bills so typing "107.33" adds to the bills instead of being swallowed by them.
func (p *page) trying(ctx context.Context, now rx.Getter[goals.Goal]) h.Node {
	return design.Anew(ctx, now, func(a, b goals.Goal) bool {
		return a.Name == b.Name && a.Form.Currency == b.Form.Currency && (a.Pays == nil) == (b.Pays == nil) && design.Same(a.Bills, b.Bills)
	}, func(ctx context.Context, first goals.Goal) h.Node { return p.tryingFor(ctx, first, now) })
}

func (p *page) tryingFor(ctx context.Context, first goals.Goal, now rx.Getter[goals.Goal]) h.Node {
	extra := first.Pays != nil && first.Bills != nil && first.Bills.IsPositive()
	field := widgets.Field{Name: "amount", Label: kit.Msg("web.goals.try.amount")}
	if extra {
		field.Label = kit.Msg("web.goals.try.extra")
		field.Help = kit.Msg("web.goals.try.extra.help", with("bills", design.AmountText(*first.Bills)))
	}
	return design.Worksheet(ctx, design.WorksheetOpts[plan]{
		Saved: func(t *rx.Track) plan {
			if extra {
				return plan{now(t).Extra}
			}
			return plan{now(t).Monthly}
		},
		Fields: func(m *validate.TypedForm[plan]) []widgets.FormField[plan] {
			return []widgets.FormField[plan]{design.AmountInput(m, field,
				func(d plan) *money.Money { return d.Monthly }, func(d *plan, v *money.Money) { d.Monthly = v }, func(plan) string { return first.Form.Currency })}
		},
		Result: func(ctx context.Context, d plan) ([]design.Sentence, error) {
			if d.Monthly == nil {
				return nil, nil
			}
			if extra {
				if d.Monthly.IsNegative() {
					return nil, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "amount", Code: goals.ProblemMonthly}}}
				}
				out, err := p.area.Outcome(ctx, goals.OutcomeAsk{GoalID: first.ID, Extra: d.Monthly})
				return outcome(out), err
			}
			if !d.Monthly.IsPositive() {
				return nil, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "amount", Code: goals.ProblemMonthly}}}
			}
			out, err := p.area.Outcome(ctx, goals.OutcomeAsk{GoalID: first.ID, Monthly: d.Monthly})
			return outcome(out), err
		},
		Save: func(ctx context.Context, d plan) (kernel.Receipt, error) {
			if extra && d.Monthly != nil {
				out, err := p.area.Outcome(ctx, goals.OutcomeAsk{GoalID: first.ID, Extra: d.Monthly})
				if err != nil {
					return kernel.Receipt{}, err
				}
				return p.area.SetPlan(ctx, first.ID, out.Total)
			}
			return p.area.SetPlan(ctx, first.ID, d.Monthly)
		},
		SaveLabel: kit.Msg("web.goals.try.use"), Done: kit.Msg("web.goals.try.used", with("goal", first.Name)),
	})
}
