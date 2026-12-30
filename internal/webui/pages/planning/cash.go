// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"net/url"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// cash answers how long the cash lasts.
func (p *planner) cash(ctx context.Context) h.Node {
	data := design.ReadBy(ctx, askedDays(p.rc), p.area.Cash)
	return h.Fragment(play(ctx, p, scene[planning.Cash]{
		data: data, opening: cashOpening, lines: 8,
		canEdit: func(c planning.Cash) bool { return c.CanEdit },
		kind:    func(c planning.Cash) string { return parts(string(c.State), len(c.Missing) > 0) },
		body: func(ctx context.Context, kind string, cash rx.Getter[planning.Cash]) h.Node {
			switch kind {
			case string(planning.CashNoAccount):
				return p.nothingYet(ctx, "empty", addAccount)
			case string(planning.CashNothingDue):
				return p.nothingYet(ctx, "nothingDue", addBill)
			case nothing:
				return h.Fragment()
			}
			return column(ctx, func(ctx context.Context) h.Node { return p.cashAhead(ctx, cash) },
				func(ctx context.Context) h.Node { return columns(ctx, moves(cash), cashSum(cash)) })
		},
	}), p.basis(ctx, func(ctx context.Context) []design.Section {
		return []design.Section{told("basis.cash.title", func(*rx.Track) string { return msg(ctx, "basis.cash") })}
	}))
}

// The kinds of a view besides the states without evidence.
const (
	nothing  = ""
	evidence = "evidence"
)

// parts says which parts a state needs. Without a rate for anything the answer says all there is.
func parts(state string, missing bool) string {
	switch state {
	case string(planning.CashNoAccount):
		if missing {
			return nothing
		}
		return state
	case string(planning.CashNothingDue):
		return state
	}
	return evidence
}

func cashOpening(ctx context.Context, c planning.Cash) *design.Opening {
	var answer []design.Sentence
	switch c.State {
	case planning.CashNoAccount:
		return withoutRate(ctx, c.CanEdit, c.Missing)
	case planning.CashNothingDue:
		return nil
	case planning.CashRunsOut:
		answer = append(answer, say("cash.out", figure("amount", c.Trouble.Amount, design.Bad), design.Word("day", design.OnDay(ctx, c.Trouble.Day, c.Today))), say("cash.counts"))
	case planning.CashBelowKeep:
		if c.EverydayRunsOut != nil {
			answer = append(answer, say("cash.everyday.runsOut", design.Figure("day", design.OnDay(ctx, c.EverydayRunsOut.Day, c.Today), design.Watch)))
		}
		answer = append(answer, say("cash.keep", figure("amount", c.Trouble.Amount, design.Watch), design.Word("day", design.OnDay(ctx, c.Trouble.Day, c.Today))), say("cash.counts"))
	default:
		if c.EverydayRunsOut != nil {
			answer = append(answer, say("cash.everyday.runsOut", design.Figure("day", design.OnDay(ctx, c.EverydayRunsOut.Day, c.Today), design.Watch)))
		}
		answer = append(answer, say("cash.lasts", figure("amount", c.Low.Amount, design.Plain), design.Word("day", design.Day(ctx, c.To, c.Today))))
	}
	if c.Everyday != nil && c.WithEveryday != nil {
		answer = append(answer, everyday(ctx, c))
	}
	if c.Daily != nil && c.Payday != nil && (c.Daily.State != planning.DailyFree || c.Daily.Tight) {
		answer = append(answer, daily(ctx, c))
	}
	return &design.Opening{Answer: partial(ctx, answer, c.Missing), Links: links(ctx, c.CanEdit, c.Missing, cashLinks(ctx, c)...)}
}

// everyday says what usual spending makes of the result.
func everyday(ctx context.Context, c planning.Cash) design.Sentence {
	if c.WithEveryday.IsNegative() {
		return say("cash.everyday.short", amount("usual", *c.Everyday), amount("amount", absMoney(*c.WithEveryday)), design.Word("day", design.Day(ctx, c.To, c.Today)))
	}
	if c.EverydayRunsOut != nil && c.LowWithEveryday != nil && c.LowWithEveryday.Amount.IsNegative() {
		return say("cash.everyday.low",
			amount("usual", *c.Everyday),
			amount("low", absMoney(c.LowWithEveryday.Amount)),
			design.Word("lowDay", design.OnDay(ctx, c.LowWithEveryday.Day, c.Today)),
			amount("amount", absMoney(*c.WithEveryday)),
			design.Word("day", design.Day(ctx, c.To, c.Today)))
	}
	return say("cash.everyday", amount("usual", *c.Everyday), amount("amount", absMoney(*c.WithEveryday)), design.Word("day", design.Day(ctx, c.To, c.Today)))
}

// daily says what can be spent until the next income, or what holds it back.
func daily(ctx context.Context, c planning.Cash) design.Sentence {
	payday := design.Word("day", design.Day(ctx, c.Payday.Day, c.Today))
	switch c.Daily.State {
	case planning.DailyFree:
		return say("cash.daily", amount("amount", c.Daily.Amount), payday)
	case planning.DailyGoals:
		return say("cash.daily.goals", amount("amount", c.Daily.Goals), payday)
	}
	return say("cash.daily.none", payday)
}

func cashLinks(ctx context.Context, c planning.Cash) []widgets.Action {
	var out []widgets.Action
	if c.State != planning.CashLasts {
		out = append(out, widgets.Action{ID: "due", Label: kit.Msg("web.planning.cash.due"), Href: billsPage})
	}
	if !c.CanEdit {
		return out
	}
	label := "cash.change"
	if c.Keep == nil {
		label = "cash.set"
	}
	return append(out, widgets.Action{ID: "keep", Label: kit.Lit(msg(ctx, label)), Href: setKeep})
}

// moves are the largest amounts ahead, and how many others there are.
func moves(cash rx.Getter[planning.Cash]) func(context.Context) h.Node {
	return panel("moves", "web.planning.cash.moves", func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.planning.cash.moves"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			c := cash(t)
			rows := make([]design.Row, len(c.Grouped))
			for i, group := range c.Grouped {
				rows[i] = moveRow(ctx, c, group)
			}
			return append(rows, slices.Concat(otherRow(ctx, "cash.others.in", c.Others.In), otherRow(ctx, "cash.others.out", c.Others.Out))...)
		}})
	}, widgets.Action{ID: "bills", Label: kit.Msg("web.planning.cash.bills"), Href: billsPage, Variant: kit.Ghost})
}

// moveRow is what comes or goes with the same amount each time, on all its days.
func moveRow(ctx context.Context, c planning.Cash, move planning.CashGroup) design.Row {
	row := design.Row{ID: "item:" + move.ItemID + "|tx:" + move.TransactionID + "|" + move.Amount.String(), Title: move.Name, Total: &kernel.Total{Amount: move.Amount}, Signed: true}
	for i, due := range move.Days {
		fact := design.Fact{Text: design.DayAlone(ctx, due, c.Today)}
		if move.Overdue && i == 0 {
			fact = design.Fact{Text: msg(ctx, "cash.overdue", i18n.Str("day", fact.Text)), Tone: design.Bad}
		} else if due.Before(c.Today) {
			fact.Text = msg(ctx, "cash.since", i18n.Str("day", fact.Text))
		}
		row.Facts = append(row.Facts, fact)
	}
	switch {
	case move.ItemID != "":
		row.Href = billsPage + "?" + url.Values{design.OpenKey: {move.ItemID}}.Encode()
	case move.TransactionID != "":
		row.Href = "/transactions?" + url.Values{design.OpenKey: {move.TransactionID}}.Encode()
	}
	if move.Amount.IsPositive() {
		row.Tone = design.Good
	}
	return row
}

// otherRow says how many payments are not in the list, and what they add up to. Without any there is none.
func otherRow(ctx context.Context, key string, sum *planning.CashSum) []design.Row {
	if sum == nil {
		return nil
	}
	row := design.Row{ID: key, Title: plural(ctx, key, sum.Count), Total: &kernel.Total{Amount: sum.Amount}, Signed: true}
	if sum.Amount.IsPositive() {
		row.Tone = design.Good
	}
	return []design.Row{row}
}

// cashSum shows how what there is now becomes what is left on the last day.
func cashSum(cash rx.Getter[planning.Cash]) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.KeyFigure(ctx, design.KeyFigureOpts{
			Title: kit.Msg("web.planning.sum"), Said: true,
			Figure: func(t *rx.Track) kernel.Total { c := cash(t); return kernel.Total{Amount: c.End, Missing: c.Missing} },
			Sum: kit.Fn(func(t *rx.Track) string {
				c := cash(t)
				return msg(ctx, "cash.end", i18n.Str("day", design.Day(ctx, c.To, c.Today)))
			}),
			Rows: func(t *rx.Track) []design.Row {
				c := cash(t)
				now := term("now", msg(ctx, "cash.start"), c.Start.Amount, false)
				if !c.DueToday.IsZero() {
					now.Detail = msg(ctx, "cash.start.tonight", i18n.Str("amount", design.FullAmount(c.Tonight)))
				}
				return []design.Row{now, term("in", msg(ctx, "cash.in"), c.In.Amount, true), term("out", msg(ctx, "cash.outgo"), negMoney(c.Out.Amount), true)}
			},
		})
	}
}
