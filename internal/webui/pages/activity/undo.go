// SPDX-License-Identifier: MIT

package activity

import (
	"context"
	"fmt"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// undo shows what taking a change back would do, and does it. The change may be days old and
// somebody else's, so nothing happens before the person has seen this.
func (p *history) undo(ctx context.Context, plan rx.Getter[activity.Plan]) h.Node {
	return h.Key(func(t *rx.Track) bool { return plan(t).Blocked != activity.NotBlocked }, func(ctx context.Context, blocked bool) h.Node {
		o := design.RecordOpts{Answer: func(t *rx.Track) []design.Sentence { return p.outcome(ctx, t, plan(t)) }}
		if blocked {
			return design.Record(ctx, o)
		}
		o.Main = &widgets.Action{ID: "undo-do", OnClick: func() { p.run(ctx, plan(rx.Untracked())) }, Label: kit.Fn(func(t *rx.Track) string {
			return words(ctx, "web.activity.%s.do", plan(t))
		}), Disabled: p.do.IsBusy}
		o.Sections = []design.Section{
			{
				Title: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, "web.activity.undo.fields."+string(plan(t).Effect)) }),
				When:  func(t *rx.Track) bool { return len(plan(t).Fields) > 0 }, Body: plannedFields(plan),
			},
			{
				Title: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, "web.activity."+direction(plan(t))+".with") }),
				When:  func(t *rx.Track) bool { return len(plan(t).Also) > 0 }, Body: func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.activity.undo.with"), Plain: true, Rows: func(t *rx.Track) []design.Row {
						return lines(ctx, plan(t).Also, plan(t).Today, false)
					}})
				},
			},
			{
				Title: kit.Msg("web.activity.undo.balances"),
				When:  func(t *rx.Track) bool { return len(plan(t).Balances)+len(plan(t).Unknown) > 0 }, Body: func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.activity.undo.balances"), Plain: true, Rows: func(t *rx.Track) []design.Row {
						return balances(ctx, plan(t))
					}})
				},
			},
		}
		return design.Record(ctx, o)
	})
}

// direction is the word in the copy keys for what the drawer does.
func direction(plan activity.Plan) string {
	if plan.PutsBack {
		return "back"
	}
	return "undo"
}

// words is a message about the change and all that go with it. key has a place for the direction.
func words(ctx context.Context, key string, plan activity.Plan) string {
	count := 1 + len(plan.Also)
	return design.Plural(ctx, fmt.Sprintf(key, direction(plan)), count)
}

// run does what the drawer shows. When that is no longer how it would go, the kernel refuses and
// the drawer shows the new plan first.
func (p *history) run(ctx context.Context, plan activity.Plan) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Undo(ctx, plan.Change.ID, plan.Stamp) },
		Done: kit.Lit(words(ctx, "web.activity.%s.done", plan)),
		Then: func(kernel.Receipt) {
			p.leave()
			p.data.Reload()
		},
		Conflict: func() {
			p.changed.Set(true)
			p.opened.Reload()
		},
	})
}

// outcome says what will happen to the record, what goes with it and what to look at afterwards, or
// why it cannot be done.
func (p *history) outcome(ctx context.Context, t *rx.Track, plan activity.Plan) []design.Sentence {
	if plan.Blocked != activity.NotBlocked {
		return refusal(ctx, plan)
	}
	var out []design.Sentence
	if p.changed.Get(t) {
		out = append(out, design.Say("web.activity.undo.changed"))
	}
	effectKey := "web.activity.undo.effect." + string(plan.Effect)
	if plan.PutsBack && plan.Effect == activity.Removed {
		effectKey = "web.activity.back.effect.removed"
	}
	out = append(out, design.SayCount(effectKey, plan.Change.Records, design.Word("name", subject(ctx, plan.Change))))
	if also := len(plan.Also); also > 0 {
		out = append(out, design.SayCount("web.activity."+direction(plan)+".also", also))
	}
	for _, statement := range plan.Reopens {
		out = append(out, design.Say("web.activity.undo.statement", design.Word("account", statement.Account), design.Word("day", design.Day(ctx, statement.Day, plan.Today))))
	}
	for _, balance := range plan.Balances {
		if !balance.TypedIn.IsZero() {
			out = append(out, design.Say("web.activity.undo.typed", design.Word("account", balance.Account), design.Word("day", design.Day(ctx, balance.TypedIn, plan.Today))))
		}
	}
	return out
}

func refusal(ctx context.Context, plan activity.Plan) []design.Sentence {
	switch {
	case plan.Blocked == activity.Unavailable:
		return stays(ctx, plan.Change)
	case plan.Blocked == activity.BreaksRule:
		return []design.Sentence{design.Say("web.activity.blocked.rule"), design.Written(design.Word("why", design.Use(ctx).Problem(&kernel.InvalidError{Problems: []kernel.Problem{plan.Broken}})))}
	case plan.BlockedBy == "":
		return []design.Sentence{design.Say("web.activity.blocked." + string(plan.Blocked) + ".unnamed")}
	}
	return []design.Sentence{design.Say("web.activity.blocked."+string(plan.Blocked), design.Word("name", plan.BlockedBy))}
}

func plannedFields(plan rx.Getter[activity.Plan]) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Rewritten(ctx, func(t *rx.Track) string { return fmt.Sprint(plan(t).Fields) }, func(ctx context.Context) h.Node {
			shown := plan(rx.Untracked())
			write := func(now, before string) string {
				return i18n.T(ctx, "web.activity.undo.now", i18n.Str("value", before), i18n.Str("now", now))
			}
			switch shown.Effect {
			case activity.Removed:
				write = func(now, _ string) string { return now }
			case activity.Added:
				write = func(_, before string) string { return before }
			}
			return fieldList(ctx, shown.Fields, write)
		})
	}
}

// balances are the accounts as they will be, with what is in them now below their names.
func balances(ctx context.Context, plan activity.Plan) []design.Row {
	var out []design.Row
	for _, b := range plan.Balances {
		row := design.Row{ID: b.AccountID, Title: b.Account}
		row.Reading, row.Total = afterBalance(ctx, b.AfterSide(), b.After)
		row.Detail = nowBalance(ctx, b.NowSide(), b.Now)
		out = append(out, row)
	}
	for _, account := range plan.Unknown {
		out = append(out, design.Row{ID: "unknown " + account, Title: account, Detail: i18n.T(ctx, "web.activity.undo.unknown")})
	}
	return out
}

func afterBalance(ctx context.Context, side activity.DebtSide, amount money.Money) (string, *kernel.Total) {
	switch side {
	case activity.SideOwed:
		return i18n.T(ctx, "web.activity.undo.owe", i18n.Str("amount", design.AmountText(amount.Abs()))), nil
	case activity.SideFavor:
		return i18n.T(ctx, "web.activity.undo.favor", i18n.Str("amount", design.AmountText(amount.Abs()))), nil
	case activity.SideZero:
		return "", &kernel.Total{Amount: amount.Abs()}
	default:
		return "", &kernel.Total{Amount: amount}
	}
}

func nowBalance(ctx context.Context, side activity.DebtSide, amount money.Money) string {
	switch side {
	case activity.SideOwed:
		return i18n.T(ctx, "web.activity.undo.oweNow", i18n.Str("amount", design.AmountText(amount.Abs())))
	case activity.SideFavor:
		return i18n.T(ctx, "web.activity.undo.favorNow", i18n.Str("amount", design.AmountText(amount.Abs())))
	case activity.SideZero:
		return i18n.T(ctx, "web.activity.undo.balanceNow", i18n.Str("amount", design.AmountText(amount.Abs())))
	default:
		return i18n.T(ctx, "web.activity.undo.balanceNow", i18n.Str("amount", design.AmountText(amount)))
	}
}
