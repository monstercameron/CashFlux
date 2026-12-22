// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"net/url"
	"time"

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
			return columns(ctx, p.cashAhead(cash), p.moves(cash))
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
		answer = append(answer, say("cash.keep", figure("amount", c.Trouble.Amount, design.Watch), design.Word("day", on(ctx, c.Trouble.Day, c.Today)), amount("keep", *c.Keep)))
	default:
		answer = append(answer, say("cash.lasts", design.Word("day", design.Day(ctx, c.To, c.Today)),
			figure("amount", c.Low.Amount, design.Plain), design.Word("low", on(ctx, c.Low.Day, c.Today))))
	}
	if c.Everyday != nil {
		answer = append(answer, say("cash.everyday", amount("amount", *c.Everyday)))
	} else {
		answer = append(answer, say("cash.everydayUnknown"))
	}
	var due []widgets.Action
	if c.State != planning.CashLasts {
		due = append(due, widgets.Action{ID: "due", Label: kit.Msg("web.planning.cash.due"), Href: billsPage})
	}
	return &design.Opening{Answer: partial(answer, c.Missing), Links: links(ctx, c.CanEdit, c.Missing, due...)}
}

// cashAhead is the line of the cash, with the amount to keep.
func (p *planner) cashAhead(cash rx.Getter[planning.Cash]) func(context.Context) h.Node {
	return panel("ahead", "", func(ctx context.Context) h.Node {
		return h.Fragment(
			p.segmented(ctx, daysKey, "web.planning.days", "60", "30", "90"),
			design.Trend(ctx, design.TrendOpts{
				Title: kit.Msg("web.planning.cash.chart"), Name: kit.Msg("web.planning.cash.now"),
				Past:      func(t *rx.Track) []design.DayAmount { return firstDay(cash(t).Days) },
				Expected:  func(t *rx.Track) []design.DayAmount { return laterDays(cash(t).Days) },
				OtherName: kit.Msg("web.planning.cash.floor"),
				Other:     func(t *rx.Track) []design.DayAmount { return floor(cash(t)) },
			}),
			h.Key(func(t *rx.Track) string { c := cash(t); return keepText(ctx, c) }, func(ctx context.Context, text string) h.Node {
				c := cash(rx.Untracked())
				label := "cash.change"
				if c.Keep == nil {
					label = "cash.set"
				}
				items := []func(context.Context) h.Node{}
				if text != "" {
					items = append(items, func(ctx context.Context) h.Node { return paragraph(ctx, text) })
				}
				if c.CanEdit {
					items = append(items, func(ctx context.Context) h.Node {
						return kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "keep", Size: kit.SizeSm}, Label: kit.Msg("web.planning." + label), Variant: kit.Ghost, Href: setKeep})
					})
				}
				return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Between: true, AlignItems: widgets.AlignItemsCenter, Items: items})
			}),
		)
	})
}

// floor is a line at the amount to keep, from the first day to the last.
func floor(c planning.Cash) []design.DayAmount {
	if c.Keep == nil || len(c.Days) == 0 {
		return nil
	}
	return []design.DayAmount{{Day: c.Days[0].Day, Amount: *c.Keep}, {Day: c.To, Amount: *c.Keep}}
}

func keepText(ctx context.Context, c planning.Cash) string {
	if c.Keep == nil {
		return ""
	}
	return msg(ctx, "cash.kept", i18n.Str("amount", design.AmountText(*c.Keep)))
}

// moves are the largest amounts ahead, and the sum that leads to the last day.
func (p *planner) moves(cash rx.Getter[planning.Cash]) func(context.Context) h.Node {
	return panel("moves", "web.planning.cash.moves", func(ctx context.Context) h.Node {
		return h.Fragment(
			design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.planning.cash.moves"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				c := cash(t)
				rows := make([]design.Row, len(c.Largest))
				for i, move := range c.Largest {
					rows[i] = moveRow(ctx, c, move)
				}
				return rows
			}}),
			sum(func(t *rx.Track) []entry { return cashSum(ctx, cash(t)) }),
		)
	}, widgets.Action{ID: "bills", Label: kit.Msg("web.planning.cash.bills"), Href: billsPage, Variant: kit.Ghost})
}

func moveRow(ctx context.Context, c planning.Cash, move planning.CashMove) design.Row {
	day := i18n.Str("day", design.Day(ctx, move.Day, c.Today))
	row := design.Row{
		ID: move.ItemID + move.TransactionID + move.Day.Format(time.DateOnly), Title: move.Name, Total: &kernel.Total{Amount: move.Amount}, Signed: true,
		Facts: []design.Fact{{Text: msg(ctx, "cash.dueDay", day)}},
	}
	if move.Overdue {
		row.Facts = []design.Fact{{Text: msg(ctx, "cash.overdue", day), Tone: design.Bad}}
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

func cashSum(ctx context.Context, c planning.Cash) []entry {
	out := c.Out.Amount
	out.Amount = -out.Amount
	entries := []entry{
		plain(msg(ctx, "cash.start"), c.Start.Amount),
		signed(msg(ctx, "cash.in"), c.In.Amount),
		signed(msg(ctx, "cash.outgo"), out),
		plain(msg(ctx, "cash.end", i18n.Str("day", design.Day(ctx, c.To, c.Today))), c.End),
	}
	if c.Payday != nil {
		entries = append(entries, plain(msg(ctx, "cash.payday", i18n.Str("day", design.Day(ctx, c.Payday.Day, c.Today))), c.Payday.Amount))
	}
	return entries
}
