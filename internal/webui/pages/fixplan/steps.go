// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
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

// path is the whole plan in its order, as a way with the present step on it. An answer moves the
// person along.
func (p *plan) path(ctx context.Context, page rx.Getter[fixplan.Page]) h.Node {
	return h.Div(h.OnMount(func(_ context.Context, el *h.ElRef) { p.way.Store(el) }), design.Showpiece(ctx, design.ShowpieceOpts{
		ID: "path",
		Title: kit.Fn(func(t *rx.Track) string {
			now := page(t)
			if now.Done == 0 {
				return i18n.T(ctx, "web.fixplan.path.all", design.Count("steps", len(now.Steps)))
			}
			return i18n.Plural(ctx, "web.fixplan.path.done", float64(now.Done), design.Count("count", now.Done), design.Count("steps", len(now.Steps)))
		}),
		Picture: design.PathPicture(func(t *rx.Track) []design.PathStop { return stops(ctx, page(t)) }, func(t *rx.Track) string { return here(page(t)) }),
		Choose:  func(id string) { p.rc.SetQuery(design.OpenKey, id, router.WithScroll(false)) }, ChooseLabel: kit.Msg("web.fixplan.path.open"),
		// The step to do now stands below the path, with everything its drawer has.
		CanChoose: func(id string) bool {
			now := page(rx.Untracked())
			return now.Now >= len(now.Steps) || id != here(now)
		},
	}))
}

// here is the step to do now. With all of them done one stands at the end.
func here(p fixplan.Page) string {
	if len(p.Steps) == 0 {
		return ""
	}
	return string(p.Steps[min(p.Now, len(p.Steps)-1)].Kind)
}

func stops(ctx context.Context, p fixplan.Page) []design.PathStop {
	out := make([]design.PathStop, len(p.Steps))
	for i, step := range p.Steps {
		out[i] = design.PathStop{ID: string(step.Kind), Name: stepTitle(ctx, step), Note: note(ctx, p, i), State: design.StopOpen}
		switch step.State {
		case fixplan.Done:
			out[i].State = design.StopDone
		case fixplan.Unknown:
			out[i].State = design.StopUnclear
		}
	}
	return out
}

// note says more about the step at i than whether it is done, open or cannot be judged.
func note(ctx context.Context, p fixplan.Page, i int) string {
	step, without := p.Steps[i], unrated(p.Steps[i])
	parts := []string{turn(ctx, p, i), detail(ctx, step, p, len(step.Debts)-without)}
	if without > 0 {
		parts = append(parts, i18n.Plural(ctx, "web.fixplan.debts.without", float64(without), design.Count("count", without)))
	}
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), ". ")
}

// turn is when a step comes, in a word or two, for the ones that are open. Only the questions to
// answer now are called that. That the others come later is what the path shows.
func turn(ctx context.Context, p fixplan.Page, i int) string {
	switch step := p.Steps[i]; {
	case step.State == fixplan.NoEnd:
		return i18n.T(ctx, "web.fixplan.is.noEnd")
	case i >= p.Now && i < p.Now+p.Questions:
		return question(ctx, i-p.Now+1, p.Questions)
	case i == p.Now && step.State == fixplan.FindOut:
		return i18n.T(ctx, "web.fixplan.is.find")
	case i == p.Now && step.State == fixplan.ToDo:
		return i18n.T(ctx, "web.fixplan.is.now")
	}
	return ""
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
		return i18n.Plural(ctx, "web.fixplan.debts.count", float64(known), design.Count("count", known))
	case step.Kind == fixplan.Reserve && s.Tenths > 0:
		if len(s.Cash.Missing) > 0 {
			return i18n.T(ctx, "web.fixplan.lasts.missing",
				i18n.Str("months", design.Months(ctx, s.Tenths)),
				i18n.Str("currencies", missingCurrencies(ctx, s.Cash.Missing)))
		}
		return i18n.T(ctx, "web.fixplan.lasts", i18n.Str("months", design.Months(ctx, s.Tenths)))
	case s.Target != nil:
		return have(ctx, s)
	}
	return ""
}
