// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// stepTitle names a step, with the amount of the first one of the Baby Steps once it is known.
func stepTitle(ctx context.Context, step fixplan.Step) string {
	if s := newest(step.Savings); step.Kind == fixplan.Starter && s.Target != nil {
		return i18n.T(ctx, "web.fixplan.step.starter.amount", i18n.Str("amount", design.AmountText(*s.Target)))
	}
	return i18n.T(ctx, "web.fixplan.step."+string(step.Kind))
}

// steps is the whole plan in its order.
func steps(ctx context.Context, page rx.Getter[fixplan.Page]) h.Node {
	title := kit.Fn(func(t *rx.Track) string {
		p := page(t)
		if p.Done == 0 {
			return i18n.T(ctx, "web.fixplan.list.all", i18n.Int("steps", len(p.Steps)))
		}
		return i18n.Plural(ctx, "web.fixplan.list.done", float64(p.Done), i18n.Int("count", p.Done), i18n.Int("steps", len(p.Steps)))
	})
	return design.Rows(ctx, design.RowsOpts{Label: title, Title: title, Rows: func(t *rx.Track) []design.Row {
		p := page(t)
		rows := make([]design.Row, len(p.Steps))
		for i, step := range p.Steps {
			rows[i] = design.Row{
				ID: string(step.Kind), Href: "?open=" + string(step.Kind), Facts: facts(ctx, step, p),
				Title: i18n.T(ctx, "web.fixplan.step.number", i18n.Int("number", step.Number), i18n.Str("step", stepTitle(ctx, step))),
			}
			rows[i].Reading, rows[i].Tone = reading(ctx, p, i)
		}
		return rows
	}})
}

// reading is where the step at i stands, in a word or two. Only the questions to answer now are
// called that. All other steps that are not done come later, whether they will be asked or not.
func reading(ctx context.Context, p fixplan.Page, i int) (string, design.Tone) {
	switch step := p.Steps[i]; {
	case step.State == fixplan.Done:
		return i18n.T(ctx, "web.fixplan.is.done"), design.Good
	case step.State == fixplan.Unknown:
		return i18n.T(ctx, "web.fixplan.is.unknown"), design.Watch
	case step.State == fixplan.NoEnd:
		return i18n.T(ctx, "web.fixplan.is.noEnd"), design.Plain
	case i >= p.Now && i < p.Now+p.Questions:
		return question(ctx, i-p.Now+1, p.Questions), design.Plain
	case i == p.Now && step.State == fixplan.FindOut:
		return i18n.T(ctx, "web.fixplan.is.find"), design.Plain
	case i == p.Now:
		return i18n.T(ctx, "web.fixplan.is.now"), design.Plain
	}
	return i18n.T(ctx, "web.fixplan.is.later"), design.Plain
}

// facts say why a step stands where it does. Debts that cannot be judged stand apart from those
// that are known to be expensive.
func facts(ctx context.Context, step fixplan.Step, p fixplan.Page) []design.Fact {
	var out []design.Fact
	without := unrated(step)
	if text := detail(ctx, step, p, len(step.Debts)-without); text != "" {
		out = append(out, design.Fact{Text: text})
	}
	if without > 0 {
		out = append(out, design.Fact{Text: i18n.Plural(ctx, "web.fixplan.debts.without", float64(without), i18n.Int("count", without)), Tone: design.Watch})
	}
	return out
}

// detail is the fact about a step, with known as the number of debts that belong there for sure.
func detail(ctx context.Context, step fixplan.Step, p fixplan.Page, known int) string {
	s := newest(step.Savings)
	switch {
	case step.Answer == fixplan.NotMine:
		return i18n.T(ctx, "web.fixplan.said.none")
	case step.Answer == fixplan.Yes && step.Answered.IsZero():
		return i18n.T(ctx, "web.fixplan.said.once")
	case step.Answer == fixplan.Yes:
		return i18n.T(ctx, "web.fixplan.said", i18n.Str("day", design.Day(ctx, step.Answered, p.Today)))
	case known > 0:
		return i18n.Plural(ctx, "web.fixplan.debts.count", float64(known), i18n.Int("count", known))
	case step.Kind == fixplan.Reserve && s.Tenths > 0:
		return i18n.T(ctx, "web.fixplan.lasts", i18n.Str("months", design.Months(ctx, s.Tenths)))
	case s.Target != nil:
		return i18n.T(ctx, "web.fixplan.have", i18n.Str("cash", design.AmountText(s.Cash.Amount)), i18n.Str("target", design.AmountText(*s.Target)))
	}
	return ""
}
