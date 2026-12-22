// SPDX-License-Identifier: MIT

package planning

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// trim is what the field holds: how much less to spend each month.
type trim struct{ Less *money.Money }

// noPace is the kind of a year with nothing to go on yet, and plansOnly of one without a figure.
const (
	noPace    = "noPace"
	plansOnly = "plansOnly"
)

// year answers where net worth leads, and holds the plans.
func (p *planner) year(ctx context.Context) h.Node {
	asked := func(t *rx.Track) string { return p.rc.Query(t, amountKey) }
	data := design.ReadBy(ctx, asked, p.area.Year)
	return h.Fragment(play(ctx, p, scene[planning.Year]{
		data: data, opening: yearOpening, lines: 8,
		canEdit: func(y planning.Year) bool { return y.CanEdit },
		kind: func(y planning.Year) string {
			switch {
			case y.State == planning.YearNoPace:
				return noPace
			case y.State == planning.YearNoAccount && len(y.Plans) > 0:
				return plansOnly
			}
			return parts(string(y.State), len(y.Missing) > 0)
		},
		body: func(ctx context.Context, kind string, year rx.Getter[planning.Year]) h.Node {
			plans := func(ctx context.Context) h.Node { return p.plans(ctx, year) }
			switch kind {
			case string(planning.YearNoAccount):
				return p.nothingYet(ctx, "empty", addAccount)
			case nothing, plansOnly:
				return plans(ctx)
			case noPace:
				return column(ctx, yearAhead(year), plans)
			}
			return column(ctx, yearAhead(year), func(ctx context.Context) h.Node {
				return columns(ctx, panel("trim", "", func(ctx context.Context) h.Node { return p.trim(ctx, year) }), plans)
			})
		},
	}), p.planDrawer(ctx, data))
}

func yearOpening(ctx context.Context, y planning.Year) *design.Opening {
	switch y.State {
	case planning.YearNoAccount:
		return withoutRate(ctx, y.CanEdit, y.Missing)
	case planning.YearNoPace:
		return &design.Opening{
			Answer: partial([]design.Sentence{say("noPace", design.Word("day", on(ctx, y.Ready, y.Today)))}, y.Missing),
			Links:  links(ctx, y.CanEdit, y.Missing)[1:], // there is no usual month to explain
		}
	}
	return &design.Opening{Answer: partial([]design.Sentence{yearAnswer(y)}, y.Missing), Links: links(ctx, y.CanEdit, y.Missing)}
}

func yearAnswer(y planning.Year) design.Sentence {
	if y.Tried != nil {
		return say("year.tried", amount("less", y.Tried.Less), figure("amount", y.Tried.End.Amount, design.Plain),
			month("month", y.Tried.End.Day), amount("change", y.Tried.More))
	}
	end, when := figure("amount", y.End.Amount, design.Plain), month("month", y.End.Day)
	switch y.State {
	case planning.YearBelowZero:
		return say("year.below", design.Figure("month", design.Month(y.BelowFrom), design.Watch))
	case planning.YearSame:
		return say("year.same", end)
	}
	return say("year."+string(y.State), end, when, amount("change", y.Change))
}

// yearAhead is net worth behind and ahead, with what is tried beside it.
func yearAhead(year rx.Getter[planning.Year]) func(context.Context) h.Node {
	return panel("ahead", "", func(ctx context.Context) h.Node {
		return h.Fragment(
			design.Trend(ctx, design.TrendOpts{
				Title: kit.Fn(func(t *rx.Track) string {
					if len(year(t).Usual) == 0 {
						return msg(ctx, "year.sofar")
					}
					return msg(ctx, "year.chart")
				}),
				OtherName: kit.Msg("web.planning.year.changed"),
				Past:      func(t *rx.Track) []design.DayAmount { return days(year(t).Past) },
				Expected:  func(t *rx.Track) []design.DayAmount { return days(year(t).Usual) },
				Other: func(t *rx.Track) []design.DayAmount {
					if tried := year(t).Tried; tried != nil {
						return days(tried.Days)
					}
					return nil
				},
			}),
			note(func(t *rx.Track) string {
				y := year(t)
				if y.Real == nil {
					return ""
				}
				return msg(ctx, "year.real", i18n.Str("amount", whole(*y.Real)), i18n.Str("percent", design.Percent(y.Inflation)))
			}),
		)
	})
}

// trim tries spending less.
func (p *planner) trim(ctx context.Context, year rx.Getter[planning.Year]) h.Node {
	first := year(rx.Untracked())
	start := trim{}
	if first.Tried != nil {
		start.Less = &first.Tried.Less
	}
	o := design.WorksheetOpts[trim]{
		Title: kit.Msg("web.planning.try"), Start: start,
		Fields: func(model *validate.TypedForm[trim]) []widgets.FormField[trim] {
			return []widgets.FormField[trim]{design.AmountInput(model, widgets.Field{Name: "less", Label: kit.Msg("web.planning.year.less")},
				func(v trim) *money.Money { return v.Less }, func(v *trim, less *money.Money) { v.Less = less }, func(trim) string { return first.Now.Amount.Currency })}
		},
		Tried: func(v trim) { p.try(viewYear, map[string]string{amountKey: decimal(v.Less)}) },
	}
	if first.CanEdit {
		o.Link = &widgets.Action{ID: "keep", Label: kit.Msg("web.planning.year.save"), OnClick: func() { p.show(map[string]string{design.OpenKey: design.OpenNew}) }}
	}
	return h.Fragment(design.Worksheet(ctx, o), note(func(t *rx.Track) string { return most(ctx, year(t)) }))
}

// most tells somebody who tries to save more than is spent how much there is to save.
func most(ctx context.Context, y planning.Year) string {
	if y.Tried == nil || y.Tried.Most == nil {
		return ""
	}
	return msg(ctx, "year.most", i18n.Str("amount", whole(*y.Tried.Most)))
}
