// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Debts keeps the answer to whether a goal is there to pay off a debt. Goals is it.
type Debts interface {
	AnswerDebt(ctx context.Context, goalID, accountID string, yes bool) (goals.Freed, error)
}

// pair is a goal that may be there to pay off a debt.
type pair struct{ goalID, goal, debtID, debt string }

// asks returns the first goal that nobody has said this about, for a person who may answer.
func (s sheet) asks() pair {
	i := slices.IndexFunc(s.LeftOut, func(left allocation.LeftOut) bool { return left.Why == allocation.MaybeDebt })
	if i < 0 || !s.CanEdit {
		return pair{}
	}
	left := s.LeftOut[i]
	return pair{left.RecordID, left.Name, left.DebtID, left.Debt}
}

// debtQuestion asks quietly, one pair at a time. Until somebody answers, only the debt gets money.
func (p *page) debtQuestion(_ context.Context, now rx.Getter[sheet]) h.Node {
	return h.Key(func(t *rx.Track) pair { return now(t).asks() }, func(ctx context.Context, asked pair) h.Node {
		if asked == (pair{}) {
			return h.Fragment()
		}
		goal, debt := i18n.Str("goal", asked.goal), i18n.Str("debt", asked.debt)
		answer := func(yes bool, done string) func() {
			return func() {
				p.run(kit.Msg(done, goal, debt), nil, func(ctx context.Context) (kernel.Receipt, error) {
					freed, err := p.debts.AnswerDebt(ctx, asked.goalID, asked.debtID, yes)
					return freed.Receipt, err
				})
			}
		}
		return design.Notice(ctx, widgets.AlertOpts{
			Common: kit.Common{ID: "debt-question"}, Tone: widgets.ToneNeutral, NoIcon: true,
			Title: kit.Msg("web.allocate.debt.ask", goal, debt), Text: kit.Msg("web.allocate.debt.text"),
			Actions: []widgets.Action{
				{ID: "debt-yes", Label: kit.Msg("web.allocate.debt.yes"), Variant: kit.Outline, Busy: p.do.IsBusy, OnClick: answer(true, "web.allocate.debt.yesDone")},
				{ID: "debt-no", Label: kit.Msg("web.allocate.debt.no"), Variant: kit.Ghost, Busy: p.do.IsBusy, OnClick: answer(false, "web.allocate.debt.noDone")},
			},
		})
	})
}
