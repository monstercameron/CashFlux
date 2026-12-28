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

	"github.com/monstercameron/CashFlux/internal/kernel"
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
				return column(ctx, yearAhead(year, nil), plans)
			}
			return column(ctx, yearAhead(year, func(ctx context.Context) h.Node { return p.trim(ctx, year) }), plans)
		},
	}), p.planDrawer(ctx, data))
}

func yearOpening(ctx context.Context, y planning.Year) *design.Opening {
	switch y.State {
	case planning.YearNoAccount:
		return withoutRate(ctx, y.CanEdit, y.Missing)
	case planning.YearNoPace:
		return &design.Opening{
			Answer: partial(ctx, []design.Sentence{say("noPace", design.Word("day", on(ctx, y.Ready, y.Today)))}, y.Missing),
			Links:  links(ctx, y.CanEdit, y.Missing)[1:], // there is no usual month to explain
		}
	}
	return &design.Opening{Answer: partial(ctx, yearAnswer(y), y.Missing), Links: links(ctx, y.CanEdit, y.Missing)}
}

func yearAnswer(y planning.Year) []design.Sentence {
	if y.Tried != nil {
		return []design.Sentence{
			say("year.end", figure("amount", y.Tried.End.Amount, design.Plain), month("month", y.Tried.End.Day)),
			say("year.tried", amount("change", y.Tried.More), amount("less", y.Tried.Less)),
		}
	}
	end := figure("amount", y.End.Amount, design.Plain)
	switch y.State {
	case planning.YearBelowZero:
		return []design.Sentence{say("year.below", design.Figure("month", design.Month(y.BelowFrom), design.Watch))}
	case planning.YearSame:
		return []design.Sentence{say("year.same", end)}
	}
	return []design.Sentence{say("year.end", end, month("month", y.End.Day)), say("year."+string(y.State), amount("change", y.Change))}
}

// yearAhead is net worth behind and ahead. The line shows what is tried, and the usual pace behind it.
func yearAhead(year rx.Getter[planning.Year], control func(context.Context) h.Node) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID:      "year",
			Title:   kit.Fn(func(t *rx.Track) string { return yearTitle(ctx, year(t)) }),
			Control: control,
			Picture: design.LinePicture(design.LineOpts{
				Line: func(t *rx.Track) []design.DayAmount { return days(year(t).Past) },
				Expected: func(t *rx.Track) []design.DayAmount {
					if y := year(t); y.Tried != nil {
						return days(y.Tried.Days)
					}
					return days(year(t).Usual)
				},
				Other: func(t *rx.Track) []design.DayAmount {
					if y := year(t); y.Tried != nil {
						return days(y.Usual)
					}
					return nil
				},
				OtherName: kit.Fn(func(t *rx.Track) string {
					if year(t).Tried == nil {
						return ""
					}
					return msg(ctx, "year.usual")
				}),
				Mark: func(t *rx.Track) *design.LineMark { return yearMark(ctx, year(t)) },
			}),
			Note: func(t *rx.Track) []design.Sentence {
				y := year(t)
				if y.Real == nil {
					return nil
				}
				return []design.Sentence{say("year.real", amount("amount", *y.Real), design.Word("percent", design.Percent(y.Inflation)))}
			},
		})
	}
}

// yearTitle says what moves the line.
func yearTitle(ctx context.Context, y planning.Year) string {
	switch {
	case y.Pace == nil:
		return msg(ctx, "year.sofar")
	case y.Tried != nil:
		return msg(ctx, "year.with", i18n.Str("less", whole(y.Tried.Less)))
	case y.Pace.Kept.IsNegative():
		return msg(ctx, "year.spends", i18n.Str("amount", whole(absMoney(y.Pace.Kept))))
	case y.Pace.Kept.IsZero():
		return msg(ctx, "year.even")
	}
	return msg(ctx, "year.keeps", i18n.Str("amount", whole(y.Pace.Kept)))
}

// yearMark is where the line ends. Without anything ahead that is today.
func yearMark(ctx context.Context, y planning.Year) *design.LineMark {
	end, tone := y.End, design.Plain
	switch {
	case len(y.Usual) == 0:
		return nil
	case y.Tried != nil:
		end = y.Tried.End
	case y.State == planning.YearBelowZero:
		tone = design.Watch
	}
	return &design.LineMark{Day: end.Day, Tone: tone, Text: msg(ctx, "year.mark", i18n.Str("amount", whole(end.Amount)), i18n.Str("month", design.Month(end.Day)))}
}

// trim tries spending less.
func (p *planner) trim(ctx context.Context, year rx.Getter[planning.Year]) h.Node {
	same := func(a, b planning.Year) bool {
		return a.Now.Amount.Currency == b.Now.Amount.Currency && a.CanEdit == b.CanEdit
	}
	return h.Fragment(design.Anew(ctx, year, same, p.trimming), note(func(t *rx.Track) string { return most(ctx, year(t)) }))
}

func (p *planner) trimming(ctx context.Context, first planning.Year) h.Node {
	start := trim{}
	if first.Tried != nil {
		start.Less = &first.Tried.Less
	}
	invalid := rx.New(false)
	o := design.WorksheetOpts[trim]{
		OnPage: true,
		Start:  start,
		Fields: func(model *validate.TypedForm[trim]) []widgets.FormField[trim] {
			return []widgets.FormField[trim]{design.AmountInput(model, widgets.Field{Name: "less", Label: kit.Msg("web.planning.year.less")},
				func(v trim) *money.Money { return v.Less }, func(v *trim, less *money.Money) { v.Less = less }, func(trim) string { return first.Now.Amount.Currency })}
		},
		Result: func(_ context.Context, v trim) ([]design.Sentence, error) {
			if v.Less != nil && !v.Less.IsPositive() {
				invalid.Set(true)
				p.try(viewYear, map[string]string{amountKey: ""})
				return nil, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "less", Code: planning.ProblemAmountZero}}}
			}
			invalid.Set(false)
			return nil, nil
		},
		Tried: func(v trim) {
			if v.Less != nil && !v.Less.IsPositive() {
				invalid.Set(true)
				p.try(viewYear, map[string]string{amountKey: ""})
				return
			}
			invalid.Set(false)
			p.try(viewYear, map[string]string{amountKey: decimal(v.Less)})
		},
		OnUnread: func() {
			invalid.Set(false)
			p.try(viewYear, map[string]string{amountKey: ""})
		},
	}
	if first.CanEdit {
		o.Link = &widgets.Action{ID: "keep", Label: kit.Msg("web.planning.year.save"), Disabled: invalid.Get, OnClick: func() { p.show(map[string]string{design.OpenKey: design.OpenNew}) }}
	}
	return design.Worksheet(ctx, o)
}

// most tells somebody who tries to save more than is spent how much there is to save.
func most(ctx context.Context, y planning.Year) string {
	if y.Tried == nil || y.Tried.Most == nil {
		return ""
	}
	return msg(ctx, "year.most", i18n.Str("amount", whole(*y.Tried.Most)))
}
