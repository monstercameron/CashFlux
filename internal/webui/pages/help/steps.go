// SPDX-License-Identifier: MIT

package help

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// stepAddress is where each first step is taken.
var stepAddress = map[help.StepID]string{
	help.StepAccount:     "/accounts?open=new",
	help.StepTransaction: "/transactions?open=new",
	help.StepBudget:      "/budgets?open=new",
	help.StepGoal:        "/goals?open=new",
}

func stepTitle(id help.StepID) string { return "web.help.step." + string(id) }

// opening says how far the first steps are, or asks what somebody needs once they are out of the way.
// The steps themselves lead on, so it has no link.
func (g *guide) opening(t *rx.Track) *design.Opening {
	page, known := g.data.Get(t)
	if !known {
		return nil
	}
	answer := []design.Sentence{design.Say("web.help.answer.ask")}
	switch {
	case len(page.Steps) == 0 || page.Hidden:
	case page.AllArchived:
		answer = []design.Sentence{design.Say("web.help.answer.archived")}
	case page.Taken == 0:
		answer = []design.Sentence{design.Say("web.help.answer.none")}
	default:
		answer = []design.Sentence{
			design.SayCount("web.help.answer.taken", page.Taken, design.Word("all", strconv.Itoa(len(page.Steps)))),
			design.Say("web.help.answer.next." + string(page.Next)),
		}
	}
	return &design.Opening{Answer: answer}
}

// steps lists the first steps, the ones already taken included. When they cannot be read only this
// part says so: people come here when something is broken.
func (g *guide) steps(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[help.Page]{Data: g.data, Lines: 4, View: func(ctx context.Context, page rx.Getter[help.Page]) h.Node {
		return h.If(func(t *rx.Track) bool { return len(page(t).Steps) > 0 }, func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return stepRows(ctx, page) },
				func(context.Context) h.Node {
					return h.If(func(t *rx.Track) bool { return page(t).Next == help.StepAccount }, func(context.Context) h.Node {
						return h.Div(h.IfElse(func(t *rx.Track) bool { return page(t).AllArchived }, lead("web.help.restore", "/accounts?archived=1"), lead("web.help.to.setup", "/setup")))
					})
				},
			}})
		})
	}})
}

func lead(label, href string) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return kit.Link(ctx, kit.LinkOpts{Label: kit.Msg(label), Href: href})
	}
}

func stepRows(ctx context.Context, page rx.Getter[help.Page]) h.Node {
	return design.Rows(ctx, design.RowsOpts{
		Label: kit.Msg("web.help.steps"), Title: kit.Msg("web.help.steps"),
		Rows: func(t *rx.Track) []design.Row {
			var rows []design.Row
			for _, step := range page(t).Steps {
				row := design.Row{ID: string(step.ID), Title: i18n.T(ctx, stepTitle(step.ID)), Href: stepAddress[step.ID]}
				if step.Done {
					row.Href, row.Reading, row.Tone = "", i18n.T(ctx, "web.help.step.done"), design.Good
				}
				rows = append(rows, row)
			}
			return rows
		},
	})
}
