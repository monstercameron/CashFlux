// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// rounding is the rule for round-ups while its drawer is open. Every change saves at once.
type rounding struct {
	page     *page
	now      rx.Getter[goals.RoundUps]
	on       *rx.Signal[bool]
	goal     *rx.Signal[string]
	accounts *rx.Signal[[]string]
}

// roundUps switches rounding up on and off and says for which goal it is.
func (p *page) roundUps(ctx context.Context) h.Node {
	open := p.follow(ctx)
	r := &rounding{page: p, on: rx.New(false), goal: rx.New(""), accounts: kit.NewList()}
	r.now = func(t *rx.Track) goals.RoundUps { return open(t).roundUps }
	rx.WatchSync(ctx, func(t *rx.Track) { r.show(r.now(t).Rule) })
	return stacked(ctx,
		func(ctx context.Context) h.Node {
			return kit.Switch(ctx, kit.SwitchOpts{Common: kit.Common{ID: "round-on"}, Label: kit.Msg("web.goals.round.on"), LabelPos: kit.CheckLabelEnd, On: r.on, OnChange: r.turn})
		},
		said(ctx, kit.Msg("web.goals.round.text")),
		func(ctx context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return r.now(t).Rule.On }, r.choices)
		})
}

// choices are the goal and the accounts, and what has come together so far.
func (r *rounding) choices(ctx context.Context) h.Node {
	return stacked(ctx,
		func(ctx context.Context) h.Node {
			return kit.Select(ctx, kit.SelectOpts{
				Common: kit.Common{ID: "round-goal"}, Label: kit.Msg("web.goals.round.goal"), Value: r.goal,
				OptionsFn: func(t *rx.Track) []kit.Option { return choiceOptions(r.now(t).Goals) },
				OnChange:  func(id string) { r.save(func(rule *goals.RoundUpRule) { rule.GoalID = id }) },
			})
		},
		func(ctx context.Context) h.Node {
			return kit.MultiSelect(ctx, kit.MultiSelectOpts{
				Common: kit.Common{ID: "round-accounts"}, Label: kit.Msg("web.goals.round.accounts"), Values: r.accounts, Placeholder: kit.Msg("web.goals.round.all"),
				OptionsFn: func(t *rx.Track) []kit.Option { return choiceOptions(r.now(t).Accounts) },
				OnChange:  func(ids []string) { r.save(func(rule *goals.RoundUpRule) { rule.AccountIDs = slices.Clone(ids) }) },
			})
		},
		said(ctx, kit.Fn(func(t *rx.Track) string {
			jar := r.now(t)
			return i18n.T(ctx, "web.goals.round.jar", with("amount", design.AmountText(jar.Amount.Amount)), with("day", design.Day(ctx, jar.Since, r.page.data.Peek().Today)))
		})))
}

func (r *rounding) show(rule goals.RoundUpRule) {
	r.on.Set(rule.On)
	r.goal.Set(rule.GoalID)
	r.accounts.Set(slices.Clone(rule.AccountIDs))
}

// turn switches the rule on or off. The first time, it is for the goal that comes first.
func (r *rounding) turn(on bool) {
	r.save(func(rule *goals.RoundUpRule) {
		if choices := r.now(rx.Untracked()).Goals; on && rule.GoalID == "" && len(choices) > 0 {
			rule.GoalID = choices[0].ID
		}
		rule.On = on
	})
}

func (r *rounding) save(change func(*goals.RoundUpRule)) {
	before := r.now(rx.Untracked()).Rule
	rule := before
	change(&rule)
	r.page.do.Queue(design.RunOpts{Done: kit.Msg("web.goals.round.saved"), Do: func(ctx context.Context) (kernel.Receipt, error) {
		receipt, err := r.page.area.SetRoundUps(ctx, rule)
		if err != nil {
			r.show(before) // the message says why, and the controls what still holds
		}
		return receipt, err
	}})
}
