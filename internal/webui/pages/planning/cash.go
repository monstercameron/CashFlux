// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"net/url"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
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
		answer = append(answer, say("cash.out", figure("amount", c.Trouble.Amount, design.Bad), design.Word("day", on(ctx, c.Trouble.Day, c.Today))))
	case planning.CashBelowKeep:
		answer = append(answer, say("cash.keep", figure("amount", c.Trouble.Amount, design.Watch), design.Word("day", on(ctx, c.Trouble.Day, c.Today))))
	default:
		answer = append(answer, say("cash.lasts", design.Word("day", design.Day(ctx, c.To, c.Today)), figure("amount", c.Low.Amount, design.Plain)))
	}
	if c.Everyday != nil {
		answer = append(answer, say("cash.everyday", amount("amount", *c.Everyday)))
	} else {
		answer = append(answer, say("cash.everydayUnknown"))
	}
	if c.Daily != nil && c.Payday != nil {
		answer = append(answer, daily(ctx, c))
	}
	return &design.Opening{Answer: partial(answer, c.Missing), Links: links(ctx, c.CanEdit, c.Missing, cashLinks(ctx, c)...)}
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

// cashAhead is the picture of the view: the cash day by day, the payments that make it fall, and
// what should always be there.
func (p *planner) cashAhead(ctx context.Context, cash rx.Getter[planning.Cash]) h.Node {
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID:    "cash",
		Title: kit.Fn(func(t *rx.Track) string { return cashTitle(ctx, cash(t)) }),
		Control: func(ctx context.Context) h.Node {
			return p.segmented(ctx, daysKey, "web.planning.days", "60", "30", "60", "90")
		},
		Picture: design.LinePicture(design.LineOpts{
			Start: func(t *rx.Track) money.Money { return cash(t).Start.Amount },
			Line:  func(t *rx.Track) []design.DayAmount { return days(cash(t).Days) },
			Keep:  func(t *rx.Track) money.Money { return kept(cash(t)) },
			Mark:  func(t *rx.Track) *design.LineMark { return cashMark(ctx, cash(t)) },
			Drops: func(t *rx.Track) []design.LineDrop { return drops(ctx, cash(t)) },
			Says:  func(t *rx.Track, day time.Time) string { return happens(ctx, cash(t), day) },
			Today: cash(rx.Untracked()).Today,
		}),
		ChooseLabel: kit.Msg("web.planning.cash.open"),
		CanChoose:   func(id string) bool { return !dueOn(cash(rx.Untracked()), id).IsZero() },
		Choose: func(id string) {
			p.rc.Navigate(billsPage + "?view=calendar&day=" + dueOn(cash(rx.Untracked()), id).Format(time.DateOnly))
		},
		Note: func(t *rx.Track) []design.Sentence {
			if keep := cash(t).Keep; keep != nil {
				return []design.Sentence{say("cash.kept", design.Word("amount", design.AmountText(*keep)))}
			}
			return nil
		},
	})
}

func cashTitle(ctx context.Context, c planning.Cash) string {
	if c.State == planning.CashRunsOut {
		return msg(ctx, "cash.runsOut", i18n.Str("day", on(ctx, c.Trouble.Day, c.Today)))
	}
	return msg(ctx, "cash.ends", i18n.Str("day", design.Day(ctx, c.To, c.Today)), i18n.Str("amount", whole(c.End)))
}

// kept is the amount to keep, zero without one.
func kept(c planning.Cash) money.Money {
	if c.Keep == nil {
		return money.Zero(c.Start.Amount.Currency)
	}
	return *c.Keep
}

// cashMark is the day the answer is about.
func cashMark(ctx context.Context, c planning.Cash) *design.LineMark {
	key, at, tone := "cash.mark", c.Trouble, design.Watch
	switch c.State {
	case planning.CashRunsOut:
		key, tone = "cash.mark.short", design.Bad
	case planning.CashLasts:
		key, at, tone = "cash.mark.low", c.Low, design.Plain
	}
	return &design.LineMark{Day: at.Day, Tone: tone, Text: msg(ctx, key, i18n.Str("amount", whole(at.Amount)), i18n.Str("day", on(ctx, at.Day, c.Today)))}
}

// drops are the largest payments. What is overdue counts today.
func drops(ctx context.Context, c planning.Cash) []design.LineDrop {
	var out []design.LineDrop
	for _, move := range c.Largest {
		if !move.Amount.IsNegative() {
			continue
		}
		drop := design.LineDrop{Day: move.Day, Name: move.Name, Amount: move.Amount}
		if move.Overdue {
			drop.Day, drop.Name = c.Today, msg(ctx, "cash.late", i18n.Str("name", move.Name))
		}
		out = append(out, drop)
	}
	return out
}

// happens names what comes in on a day. The first one ends tonight, which is not what there is now.
func happens(ctx context.Context, c planning.Cash, day time.Time) string {
	if day.Equal(c.Today) {
		return msg(ctx, "cash.tonight")
	}
	i := slices.IndexFunc(c.Largest, func(move planning.CashMove) bool { return move.Amount.IsPositive() && move.Day.Equal(day) })
	if i < 0 {
		return ""
	}
	return msg(ctx, "cash.comesIn", i18n.Str("name", c.Largest[i].Name), i18n.Str("amount", design.FullAmount(c.Largest[i].Amount)))
}

// dueOn returns the day a part of the picture stands for when one of the largest amounts is due on
// it, else zero.
func dueOn(c planning.Cash, part string) time.Time {
	i := slices.IndexFunc(c.Largest, func(move planning.CashMove) bool {
		return move.ItemID != "" && !move.Overdue && move.Day.Format("20060102") == part
	})
	if i < 0 {
		return time.Time{}
	}
	return c.Largest[i].Day
}

// moves are the largest amounts ahead.
func moves(cash rx.Getter[planning.Cash]) func(context.Context) h.Node {
	return panel("moves", "web.planning.cash.moves", func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.planning.cash.moves"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			c := cash(t)
			rows := make([]design.Row, len(c.Largest))
			for i, move := range c.Largest {
				rows[i] = moveRow(ctx, c, move)
			}
			return rows
		}})
	}, widgets.Action{ID: "bills", Label: kit.Msg("web.planning.cash.bills"), Href: billsPage, Variant: kit.Ghost})
}

func moveRow(ctx context.Context, c planning.Cash, move planning.CashMove) design.Row {
	day := design.Day(ctx, move.Day, c.Today)
	row := design.Row{
		ID: move.ItemID + move.TransactionID + move.Day.Format(time.DateOnly), Title: move.Name, Total: &kernel.Total{Amount: move.Amount}, Signed: true,
		Facts: []design.Fact{{Text: day}},
	}
	if move.Overdue {
		row.Facts = []design.Fact{{Text: msg(ctx, "cash.overdue", i18n.Str("day", day)), Tone: design.Bad}}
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
				return []design.Row{now, term("in", msg(ctx, "cash.in"), c.In.Amount, true), term("out", msg(ctx, "cash.outgo"), c.Out.Amount.Neg(), true)}
			},
		})
	}
}
