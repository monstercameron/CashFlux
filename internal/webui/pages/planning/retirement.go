// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"errors"
	"reflect"
	"strconv"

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

// assumed is what the fields hold: the assumptions without the stamp, which changes with every save.
type assumed struct {
	Year              *int
	Added, Spent      *money.Money
	Return, Inflation *int
}

func assumedIn(a planning.Assumptions) assumed {
	return assumed{Year: a.Year, Added: a.Added, Spent: a.Spent, Return: a.Return, Inflation: a.Inflation}
}

func (a assumed) stamped(stamp kernel.Stamp) planning.Assumptions {
	return planning.Assumptions{Stamp: stamp, Year: a.Year, Added: a.Added, Spent: a.Spent, Return: a.Return, Inflation: a.Inflation}
}

// retiring is the view while it is open. tried is nil while the saved assumptions are shown.
type retiring struct {
	*planner
	data    *design.Data[planning.Retirement]
	tried   *rx.Signal[*planning.Assumptions]
	command *design.Command
}

// retirement answers how long savings last after work.
func (p *planner) retirement(ctx context.Context) h.Node {
	r := &retiring{planner: p, tried: rx.New[*planning.Assumptions](nil), command: design.NewCommand(ctx)}
	r.data = design.ReadBy(ctx, r.tried.Get, p.area.Retirement)
	return h.Fragment(play(ctx, p, scene[planning.Retirement]{
		data: r.data, opening: r.answer, lines: 8,
		canEdit: func(v planning.Retirement) bool { return v.CanEdit },
		kind: func(v planning.Retirement) string {
			switch v.State {
			case planning.RetirementNoAccount:
				return string(v.State)
			case planning.RetirementNoRate:
				return nothing
			}
			return evidence
		},
		body: func(ctx context.Context, kind string, value rx.Getter[planning.Retirement]) h.Node {
			switch kind {
			case string(planning.RetirementNoAccount):
				return p.nothingYet(ctx, "old", addAccount)
			case nothing:
				return h.Fragment()
			}
			return columns(ctx, panel("assumptions", "", func(ctx context.Context) h.Node { return r.sheet(ctx, value) }), func(ctx context.Context) h.Node {
				return h.If(func(t *rx.Track) bool { return len(value(t).Years) > 0 }, func(ctx context.Context) h.Node {
					return column(ctx, savings(value), takes(value), then(value))
				})
			})
		},
	}), p.basis(ctx, func(ctx context.Context) []design.Section {
		return retirementBasis(ctx, func(t *rx.Track) planning.Retirement { v, _ := r.data.Get(t); return v })
	}))
}

func (r *retiring) answer(ctx context.Context, v planning.Retirement) *design.Opening {
	switch v.State {
	case planning.RetirementNoAccount:
		return nil
	case planning.RetirementNoRate:
		return withoutRate(ctx, v.CanEdit, v.Now.Missing)
	case planning.RetirementNoYear:
		return &design.Opening{Answer: partial([]design.Sentence{say("old.noYear", figure("amount", v.Now.Amount, design.Plain))}, v.Now.Missing)}
	}
	answer := []design.Sentence{say("old", design.Word("year", strconv.Itoa(*v.Used.Year)), figure("amount", v.End, design.Plain))}
	switch v.State {
	case planning.RetirementNoSpending:
		answer = append(answer, say("old.noSpending"))
	case planning.RetirementLasts:
		answer = append(answer, sayCount("old.lasts", v.Horizon, amount("spending", *v.Used.Spent)))
	default:
		answer = append(answer, sayCount("old.short", v.LastsYears, amount("spending", *v.Used.Spent)))
	}
	o := &design.Opening{Answer: partial(answer, v.Now.Missing), Links: links(ctx, v.CanEdit, v.Now.Missing)}
	if v.CountsFromToday && v.CanEdit && !v.Differs {
		year := strconv.Itoa(*v.Saved.Year)
		o.Attention = []design.Attention{{ID: "moving", Tone: design.Watch, Text: say("old.moving"), Action: widgets.Action{
			ID: "fix", Label: kit.Lit(msg(ctx, "old.fix", i18n.Str("year", year))), Busy: r.command.IsBusy,
			OnClick: func() {
				r.command.Run(design.RunOpts{Do: r.saving(assumedIn(v.Saved)), Done: kit.Msg("web.planning.old.saved")})
			},
		}}}
	}
	return o
}

func (r *retiring) saving(a assumed) func(context.Context) (kernel.Receipt, error) {
	return func(ctx context.Context) (kernel.Receipt, error) {
		return r.area.SetRetirement(ctx, a.stamped(r.data.Peek().Saved.Stamp))
	}
}

// sheet tries assumptions and offers to save them.
func (r *retiring) sheet(ctx context.Context, value rx.Getter[planning.Retirement]) h.Node {
	currency := value(rx.Untracked()).Now.Amount.Currency
	problem := design.Use(ctx).Problem
	return design.Worksheet(ctx, design.WorksheetOpts[assumed]{
		Title: kit.Msg("web.planning.try"),
		Fields: func(model *validate.TypedForm[assumed]) []widgets.FormField[assumed] {
			return assumptionFields(model, currency)
		},
		Result: func(ctx context.Context, draft assumed) ([]design.Sentence, error) {
			saved := r.data.Peek().Saved
			if reflect.DeepEqual(draft, assumedIn(saved)) {
				r.tried.Set(nil)
				return nil, nil
			}
			asked := draft.stamped(saved.Stamp)
			if _, err := r.area.Retirement(ctx, &asked); errors.Is(err, kernel.ErrInvalid) {
				return []design.Sentence{say("old.wrong", design.Word("problem", problem(err)))}, nil
			}
			r.tried.Set(&asked)
			return nil, nil
		},
		Save:      func(ctx context.Context, draft assumed) (kernel.Receipt, error) { return r.saving(draft)(ctx) },
		Saved:     func(t *rx.Track) assumed { return assumedIn(value(t).Saved) },
		CanSave:   func(t *rx.Track) bool { return value(t).CanEdit },
		SaveLabel: kit.Msg("web.planning.old.save"), Done: kit.Msg("web.planning.old.saved"),
	})
}

func assumptionFields(model *validate.TypedForm[assumed], currency string) []widgets.FormField[assumed] {
	field := func(name, key string) widgets.Field {
		return widgets.Field{Name: name, Label: kit.Msg("web.planning.old." + key)}
	}
	household := func(assumed) string { return currency }
	spent, inflation := field("spent", "spent"), field("inflation", "inflation")
	spent.Help, inflation.Help = kit.Msg("web.planning.old.spentHelp"), kit.Msg("web.planning.old.inflationHelp")
	return append([]widgets.FormField[assumed]{
		design.NumberInput(model, field("year", "year"), func(a assumed) *int { return a.Year }, func(a *assumed, v *int) { a.Year = v }),
		design.AmountInput(model, field("added", "added"), func(a assumed) *money.Money { return a.Added }, func(a *assumed, v *money.Money) { a.Added = v }, household),
		design.AmountInput(model, spent, func(a assumed) *money.Money { return a.Spent }, func(a *assumed, v *money.Money) { a.Spent = v }, household),
	}, design.Fold(kit.Msg("web.planning.old.rates"),
		design.PercentInput(model, field("return", "return"), func(a assumed) *int { return a.Return }, func(a *assumed, v *int) { a.Return = v }),
		design.PercentInput(model, inflation, func(a assumed) *int { return a.Inflation }, func(a *assumed, v *int) { a.Inflation = v }))...)
}

// savings is the line of the savings, up to the end of work and after it.
func savings(value rx.Getter[planning.Retirement]) func(context.Context) h.Node {
	return panel("savings", "", func(ctx context.Context) h.Node {
		return design.Trend(ctx, design.TrendOpts{
			Title: kit.Msg("web.planning.old.chart"), Name: kit.Msg("web.planning.cash.now"),
			Past:     func(t *rx.Track) []design.DayAmount { return firstDay(value(t).Years) },
			Expected: func(t *rx.Track) []design.DayAmount { return laterDays(value(t).Years) },
		})
	})
}

func takes(value rx.Getter[planning.Retirement]) func(context.Context) h.Node {
	return func(context.Context) h.Node {
		return h.If(func(t *rx.Track) bool { return value(t).Needed != nil }, panel("takes", "web.planning.takes", func(ctx context.Context) h.Node {
			return sum(func(t *rx.Track) []entry { return takesSum(ctx, value(t)) })
		}))
	}
}

func takesSum(ctx context.Context, v planning.Retirement) []entry {
	if v.Needed == nil {
		return nil
	}
	reached := strconv.Itoa(v.ReachYear)
	if v.Reach != planning.ReachLater {
		reached = msg(ctx, "takes."+string(v.Reach))
	}
	out := []entry{worded(msg(ctx, "takes.need"), msg(ctx, "about", i18n.Str("amount", whole(*v.Needed)))), worded(msg(ctx, "takes.there"), reached)}
	if v.Futures != nil {
		out = append(out, worded(plural(ctx, "takes.futures", v.Horizon), msg(ctx, "takes.of", i18n.Int("count", *v.Futures))))
	}
	return out
}

// then is the end of work in the money of that year, and what it is made of.
func then(value rx.Getter[planning.Retirement]) func(context.Context) h.Node {
	return func(context.Context) h.Node {
		return h.If(func(t *rx.Track) bool { return value(t).Then != nil }, panel("then", "web.planning.then", func(ctx context.Context) h.Node {
			return h.Fragment(sum(func(t *rx.Track) []entry { return thenSum(ctx, value(t)) }), note(func(*rx.Track) string { return msg(ctx, "then.why") }))
		}))
	}
}

func thenSum(ctx context.Context, v planning.Retirement) []entry {
	if v.Then == nil {
		return nil
	}
	return []entry{
		plain(msg(ctx, "then.now"), v.Then.Now), signed(msg(ctx, "then.added"), v.Then.Added), signed(msg(ctx, "then.growth"), v.Then.Growth),
		plain(msg(ctx, "then.total", i18n.Str("year", strconv.Itoa(*v.Used.Year))), v.Then.Total),
	}
}
