// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// closing is what there is to decide at the end of a month, one part under the other. What has been
// decided leaves the list at once.
func (p *plan) closing(ctx context.Context) h.Node {
	open := p.follow(ctx)
	section := func(key string, when func(budgets.Closing) bool, body func(context.Context, rx.Getter[record]) h.Node) design.Section {
		return design.Section{
			Title: kit.Msg("web.budgets.close." + key), When: func(t *rx.Track) bool { return when(open(t).closing) },
			Body: func(ctx context.Context) h.Node { return body(ctx, open) },
		}
	}
	overSection := section("over", func(c budgets.Closing) bool { return len(c.Over) > 0 }, p.closeOver)
	overSection.Note = func(t *rx.Track) string {
		total := open(t).closing.OverTotal
		if !total.Amount.IsPositive() && total.Complete() {
			return ""
		}
		note := design.AmountText(total.Amount)
		if !total.Complete() {
			note += ". " + i18n.T(ctx, "web.budgets.answer.partial", i18n.Str("currencies", design.Listed(ctx, total.Missing)))
		}
		return note
	}
	leftSection := section("left", func(c budgets.Closing) bool {
		return c.Left.Amount.IsPositive() || c.Goes.Amount.IsPositive() || c.Pooled.Amount.IsPositive() || !c.Left.Complete() || c.Moved != nil
	}, p.closeLeft)
	if p.canEdit() {
		return h.Key(func(t *rx.Track) bool { return len(open(t).closing.Over) > 1 }, func(ctx context.Context, many bool) h.Node {
			if many {
				moveAll := panel{verb: coverVerb, id: everyID}
				overSection.Action = &widgets.Action{
					ID: "cover-all", Label: kit.Msg("web.budgets.close.moveAll"), Variant: kit.Ghost,
					OnClick: func() { p.open(moveAll) },
				}
			} else {
				overSection.Action = nil
			}
			return design.Record(ctx, design.RecordOpts{
				Answer: func(t *rx.Track) []design.Sentence { now := open(t); return ended(now.closing, now.leftover) },
				Sections: []design.Section{
					overSection,
					leftSection,
					section("raises", func(c budgets.Closing) bool { return len(c.Raises) > 0 }, p.closeRaises),
					section("next", func(budgets.Closing) bool { return true }, p.closeNext),
				},
			})
		})
	}
	return design.Record(ctx, design.RecordOpts{
		Answer: func(t *rx.Track) []design.Sentence { now := open(t); return ended(now.closing, now.leftover) },
		Sections: []design.Section{
			overSection,
			leftSection,
			section("raises", func(c budgets.Closing) bool { return len(c.Raises) > 0 }, p.closeRaises),
			section("next", func(budgets.Closing) bool { return true }, p.closeNext),
		},
	})
}

func ended(c budgets.Closing, l budgets.Leftover) []design.Sentence {
	month := design.Word("month", design.Month(c.Month))
	var out []design.Sentence
	if c.Income.Amount.IsPositive() && complete(c.Income, c.Received) {
		out = append(out, design.Say("web.budgets.close.income", month,
			design.Figure("amount", design.AmountText(c.Received.Amount), design.Plain), design.Word("income", design.AmountText(c.Income.Amount))))
	}
	toDecide := 0
	if len(c.Over) > 0 {
		toDecide++
	}
	if c.Left.Amount.IsPositive() && c.Ended && !l.CarriedAsPool && l.Month.Equal(c.Month) && l.Due && l.Amount.IsPositive() {
		toDecide++
	}
	if len(c.Raises) > 0 {
		toDecide++
	}
	switch {
	case len(c.Over)+len(c.Raises) == 0 && !c.Left.Amount.IsPositive():
		out = append(out, design.Say("web.budgets.close.nothing", month))
	case toDecide > 0:
		out = append(out, design.SayCount("web.budgets.close.toDecide", toDecide))
	}
	return out
}

func (p *plan) closeOver(ctx context.Context, open rx.Getter[record]) h.Node {
	items := func(t *rx.Track) []budgets.BudgetAmount { return open(t).closing.Over }
	return design.InlineActionList(ctx, kit.Msg("web.budgets.close.over"),
		h.ForSlice(items, func(o budgets.BudgetAmount) string { return o.ID }, func(a, b budgets.BudgetAmount) bool { return a == b },
			func(ctx context.Context, item rx.Read[budgets.BudgetAmount], index rx.Read[int]) h.Node {
				over := item.Peek()
				move := panel{verb: coverVerb, id: over.ID}
				btn := design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{
						ID:   "move-" + over.ID,
						Size: kit.SizeSm,
						AriaLabel: kit.Fn(func(t *rx.Track) string {
							return i18n.T(ctx, "web.budgets.move.title", design.Named("budget", item.Get(t).Name))
						}),
					},
					Label:   kit.Msg("web.budgets.row.move"),
					Variant: kit.Ghost,
					OnClick: func() { p.open(move) },
				})
				return design.InlineActionRow(ctx,
					func(t *rx.Track) bool { return index.Get(t) == 0 },
					func(t *rx.Track) string { return item.Get(t).Name },
					func(t *rx.Track) string {
						return i18n.T(ctx, "web.budgets.close.by", i18n.Str("amount", design.FullAmount(item.Get(t).Amount)))
					},
					design.Bad,
					btn,
				)
			}))
}

func (p *plan) closeLeft(ctx context.Context, open rx.Getter[record]) h.Node {
	// Only the month that ended last can still give what it left to a goal.
	decides := func(t *rx.Track) bool {
		now := open(t)
		return now.closing.Ended && now.closing.Goes.Amount.IsPositive() &&
			!now.leftover.CarriedAsPool && now.leftover.Month.Equal(now.closing.Month) &&
			!now.leftover.Incomplete && now.leftover.Moved == nil && !now.leftover.Skipped
	}
	text := func(t *rx.Track) string {
		now := open(t)
		out := whatIsLeft(ctx, now.closing, now.leftover)
		if where := whereItGoes(ctx, now.closing, now.leftover, p.today(t)); where != "" {
			out = append(out, where)
		}
		weekly := func(b budgets.LeftoverBudget) bool { return b.Excluded == budgets.ExcludedPeriod }
		if decides(t) && slices.ContainsFunc(now.leftover.Budgets, weekly) {
			out = append(out, i18n.T(ctx, "web.budgets.close.leftMonthly"))
		}
		return strings.Join(out, " ")
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node { return h.P(h.Text(text)) },
		func(context.Context) h.Node {
			return h.If(decides, func(ctx context.Context) h.Node { return p.leftGoal(ctx, open) })
		},
	}})
}

// whatIsLeft says what all budgets have left together, and what is not in it any more or is not handed on.
func whatIsLeft(ctx context.Context, c budgets.Closing, l budgets.Leftover) []string {
	var out []string
	say := func(key string, amount money.Money) {
		out = append(out, i18n.T(ctx, key, i18n.Str("amount", design.AmountText(amount))))
	}
	sameMonth := l.Month.Equal(c.Month)
	movedSaid := false
	if sameMonth && l.Moved != nil && c.Moved == nil {
		out = append(out, i18n.T(ctx, "web.budgets.close.movedTo",
			i18n.Str("amount", design.AmountText(l.Moved.Amount)),
			design.Named("goal", l.Moved.GoalName),
		))
		movedSaid = true
	}
	if !movedSaid && c.Left.Amount.IsPositive() && c.Moved == nil {
		if sameMonth && l.Incomplete && !l.CarriedAsPool {
			say("web.budgets.close.leftPartial", c.Left.Amount)
		} else {
			say("web.budgets.close.leftText", c.Left.Amount)
		}
		if c.OverTotal.Amount.IsPositive() {
			say("web.budgets.close.lessOver", c.OverTotal.Amount)
		}
	}
	if !c.Left.Complete() {
		out = append(out, i18n.T(ctx, "web.budgets.answer.partial", i18n.Str("currencies", design.Listed(ctx, c.Left.Missing))))
	}
	if c.Moved != nil {
		out = append(out, i18n.T(ctx, "web.budgets.close.movedLess",
			i18n.Str("moved", design.FullAmount(c.Moved.Moved)),
			design.Named("goal", c.Moved.GoalName),
			i18n.Str("more", design.FullAmount(c.Moved.SpentMore)),
			i18n.Str("left", design.FullAmount(c.Moved.Left)),
		))
	}
	if c.Added.Amount.IsPositive() && !movedSaid {
		say("web.budgets.close.added", c.Added.Amount)
	}
	return out
}

// whereItGoes says what stays in the budgets, and what becomes of the rest.
func whereItGoes(ctx context.Context, c budgets.Closing, l budgets.Leftover, today time.Time) string {
	sameMonth := l.Month.Equal(c.Month)
	if sameMonth && !l.CarriedAsPool && l.Incomplete {
		month := i18n.Str("month", design.Month(c.Month))
		switch {
		case l.RecordsFrom.IsZero():
			return i18n.T(ctx, "web.budgets.close.incompleteNone", month)
		case l.RecordsInMonth:
			return i18n.T(ctx, "web.budgets.close.incomplete", month, i18n.Str("day", design.OnDay(ctx, l.RecordsFrom, today)))
		default:
			return i18n.T(ctx, "web.budgets.close.incompleteLater", month, i18n.Str("day", design.OnDay(ctx, l.RecordsFrom, today)))
		}
	}
	if sameMonth && !l.CarriedAsPool && l.Skipped {
		return i18n.T(ctx, "web.budgets.close.wasSkipped")
	}
	if sameMonth && l.Moved != nil {
		return ""
	}
	stays, pooled, goes := c.Stays.Amount, c.Pooled.Amount, c.Goes.Amount.IsPositive()
	if stays.IsPositive() && !pooled.IsPositive() && !goes && stays == c.Left.Amount {
		return i18n.T(ctx, "web.budgets.close.stays")
	}
	if stays.IsZero() && !goes && pooled.IsPositive() && pooled == c.Left.Amount {
		return i18n.T(ctx, "web.budgets.close.pooledAll")
	}
	var out []string
	if !stays.IsZero() {
		key := "web.budgets.close.staysPart"
		if stays.IsNegative() {
			key = "web.budgets.close.staysLess"
		}
		out = append(out, i18n.T(ctx, key, i18n.Str("amount", design.AmountText(stays.Abs()))))
	}
	if pooled.IsPositive() {
		out = append(out, i18n.T(ctx, "web.budgets.close.pooledPart", i18n.Str("amount", design.AmountText(pooled))))
	}
	rest := ""
	if !stays.IsZero() || pooled.IsPositive() || c.Added.Amount.IsPositive() {
		rest = "Rest"
	}
	switch {
	case !goes:
	case l.CarriedAsPool:
		out = append(out, i18n.T(ctx, "web.budgets.close.pool"+rest))
	case !c.Ended:
		out = append(out, i18n.T(ctx, "web.budgets.close.wait"+rest, i18n.Str("month", design.Month(c.Month))))
	}
	return strings.Join(out, " ")
}

// goalOf names the goal that gets what is left.
func goalOf(left budgets.Leftover) string {
	for _, goal := range left.Goals {
		if left.Rule.On && goal.ID == left.Rule.GoalID {
			return goal.Name
		}
	}
	return ""
}

func (p *plan) leftGoal(ctx context.Context, open rx.Getter[record]) h.Node {
	now := func(t *rx.Track) budgets.Leftover { return open(t).leftover }
	chosen := design.NewSaved(ctx, design.SavedOpts[string]{
		Value: func(t *rx.Track) string {
			if rule := now(t).Rule; rule.On {
				return rule.GoalID
			}
			return ""
		},
		Done: kit.Msg("web.budgets.rules.saved"),
		Save: func(ctx context.Context, id string) (kernel.Receipt, error) {
			return p.area.SetLeftoverRule(ctx, ruleFor(now(rx.Untracked()), id))
		},
	})
	room := func(t *rx.Track) string {
		left := now(t)
		goal, amount := design.Named("goal", goalOf(left)), i18n.Str("amount", design.AmountText(left.Amount))
		switch {
		case !left.Due || left.Amount == left.Found:
			return ""
		case !left.Amount.IsPositive():
			return i18n.T(ctx, "web.budgets.close.leftNone", goal)
		}
		return i18n.T(ctx, "web.budgets.close.leftLess", goal, amount)
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			none := kit.Option{Value: "", Label: kit.Msg("web.budgets.close.noGoal")}
			goals := func(t *rx.Track) []budgets.Choice { return now(t).Goals }
			return design.Anew(ctx, goals, nil, func(ctx context.Context, goals []budgets.Choice) h.Node {
				return kit.Select(ctx, kit.SelectOpts{
					Common: kit.Common{ID: "leftover-goal", Description: kit.Fn(room)}, Label: kit.Msg("web.budgets.close.goal"),
					Value: chosen.Signal(), OnChange: chosen.Change, Options: append([]kit.Option{none}, choices(goals)...),
				})
			})
		},
		func(context.Context) h.Node {
			can := func(t *rx.Track) bool { left := now(t); return left.Due && left.Amount.IsPositive() }
			return h.If(can, func(ctx context.Context) h.Node { return p.moveLeft(ctx, open) })
		},
	}})
}

// moveLeft moves what is left as the person read it, or leaves it where it is.
func (p *plan) moveLeft(ctx context.Context, open rx.Getter[record]) h.Node {
	label := kit.Fn(func(t *rx.Track) string {
		left := open(t).leftover
		return i18n.T(ctx, "web.budgets.close.move", i18n.Str("amount", design.AmountText(left.Amount)), design.Named("goal", goalOf(left)))
	})
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
		p.quick("move-left", label, kit.Secondary, "moved", func(ctx context.Context) (kernel.Receipt, error) {
			now := open(rx.Untracked())
			return p.area.MoveLeftover(ctx, budgets.MoveLeftover{MemberID: now.member, Month: now.leftover.Month, Amount: now.leftover.Amount})
		}),
		p.quick("skip-left", kit.Msg("web.budgets.close.skip"), kit.Ghost, "skipped", func(ctx context.Context) (kernel.Receipt, error) {
			now := open(rx.Untracked())
			return p.area.SkipLeftover(ctx, now.member, now.leftover.Month)
		}),
	}})
}

// ruleFor gives what is left to a goal, or to none. The first time every budget takes part that can.
func ruleFor(left budgets.Leftover, goal string) budgets.LeftoverRule {
	rule := budgets.LeftoverRule{On: goal != "", GoalID: goal, BudgetIDs: slices.Clone(left.Rule.BudgetIDs)}
	if len(rule.BudgetIDs) > 0 {
		return rule
	}
	for _, budget := range left.Budgets {
		if budget.Excluded == "" {
			rule.BudgetIDs = append(rule.BudgetIDs, budget.ID)
		}
	}
	return rule
}

// quick is a button that does one thing at once.
func (p *plan) quick(id string, label kit.Text, look kit.Variant, done string, do func(context.Context) (kernel.Receipt, error)) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: id, Size: kit.SizeSm}, Label: label, Variant: look, Busy: p.do.IsBusy,
			OnClick: func() { p.do.Run(design.RunOpts{Do: do, Done: kit.Msg("web.budgets.close." + done)}) },
		})
	}
}

func (p *plan) closeRaises(ctx context.Context, open rx.Getter[record]) h.Node {
	raises := func(t *rx.Track) []budgets.BudgetAmount { return open(t).closing.Raises }
	repeat := kit.Fn(func(t *rx.Track) string {
		return design.Plural(ctx, "web.budgets.close.copy", len(raises(t)))
	})
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.P(kit.Msg("web.budgets.close.raisesText", i18n.Str("month", design.Month(open(rx.Untracked()).closing.Next))).Node(ctx))
		},
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.close.raises"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				return each(ctx, raises(t), func(_ context.Context, raise budgets.BudgetAmount) design.Row {
					return design.Row{ID: raise.ID, Title: raise.Name, Total: &kernel.Total{Amount: raise.Amount}}
				})
			}})
		},
		p.quick("repeat", repeat, kit.Secondary, "copied", func(ctx context.Context) (kernel.Receipt, error) {
			var ids []string
			for _, raise := range raises(rx.Untracked()) {
				ids = append(ids, raise.ID)
			}
			return p.area.CopyRaises(ctx, open(rx.Untracked()).day, ids)
		}),
	}})
}

func (p *plan) closeNext(ctx context.Context, open rx.Getter[record]) h.Node {
	next := open(rx.Untracked()).closing.Next
	return h.Div(design.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: "plan-next", Size: kit.SizeSm}, Variant: kit.Outline, OnClick: func() { p.planFor(next) },
		Label: kit.Msg("web.budgets.next.title", i18n.Str("month", design.Month(next))),
	}))
}
