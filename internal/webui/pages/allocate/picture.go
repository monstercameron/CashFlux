// SPDX-License-Identifier: MIT

package allocate

import (
	"cmp"
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Room for the places in the picture. The ones that get least are drawn as one when there are more.
const drawn = 6

// othersID is the step of all places without a step of their own. It opens nothing.
const othersID = "others"

// split is the plan whose parts are drawn: the one for the amount, or without one what would become
// of all that can be spared. It is nil when no place gets anything.
func (s sheet) split() *allocation.Plan {
	plan := &s.Plan
	if plan.Amount == nil {
		plan = s.spare
	}
	if plan == nil || plan.Amount == nil || len(takers(plan)) == 0 {
		return nil
	}
	return plan
}

// takers are the places that get something, in their order.
func takers(plan *allocation.Plan) []allocation.Place {
	return slices.DeleteFunc(slices.Clone(plan.Places), func(p allocation.Place) bool { return p.Gets == nil || p.Gets.IsZero() })
}

// picture draws how the amount is used up, one step down for each place. A press opens the place.
func (p *page) picture(_ context.Context, now rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return now(t).split() != nil }, func(ctx context.Context) h.Node {
		plan := func(t *rx.Track) allocation.Plan {
			if split := now(t).split(); split != nil {
				return *split
			}
			return allocation.Plan{Amount: &money.Money{}}
		}
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "split", Title: kit.Fn(func(t *rx.Track) string { return pictureTitle(ctx, now(t), plan(t)) }),
			Picture: design.ReasonsPicture(design.ReasonsOpts{
				From: func(t *rx.Track) design.Reason {
					return design.Reason{Name: i18n.T(ctx, "web.allocate.picture.from"), Amount: *plan(t).Amount}
				},
				To: func(t *rx.Track) design.Reason {
					return design.Reason{Name: i18n.T(ctx, "web.allocate.picture.to"), Amount: plan(t).Rest}
				},
				Reasons: func(t *rx.Track) []design.Reason { return steps(ctx, plan(t)) },
			}),
			Choose: p.open, ChooseLabel: kit.Msg("web.allocate.picture.open"), CanChoose: func(id string) bool { return id != othersID },
			Waits: func(t *rx.Track) bool { return now(t).look != p.look(t) },
		})
	})
}

func pictureTitle(ctx context.Context, s sheet, plan allocation.Plan) string {
	switch {
	case s.Amount == nil:
		return i18n.T(ctx, "web.allocate.picture.spare", amount("amount", *plan.Amount))
	case plan.Rest.IsZero():
		return i18n.T(ctx, "web.allocate.picture.all", amount("amount", *plan.Amount))
	}
	return i18n.T(ctx, "web.allocate.picture.some", amount("rest", plan.Rest), amount("amount", *plan.Amount))
}

// steps are the places with what each takes off the amount.
func steps(ctx context.Context, plan allocation.Plan) []design.Reason {
	places := takers(&plan)
	alone := len(places)
	if alone > drawn {
		alone = drawn - 1
		slices.SortStableFunc(places, func(a, b allocation.Place) int { return cmp.Compare(b.Gets.Amount, a.Gets.Amount) })
	}
	out := make([]design.Reason, 0, drawn)
	left := *plan.Amount
	for _, place := range places[:alone] {
		out = append(out, design.Reason{ID: place.ID, Name: place.Name, Amount: place.Gets.Neg()})
		left.Amount -= place.Gets.Amount
	}
	if more := len(places) - alone; more > 0 {
		out = append(out, design.Reason{ID: othersID, Name: i18n.Plural(ctx, "web.allocate.picture.others", float64(more), i18n.Int("count", more)),
			Amount: money.New(plan.Rest.Amount-left.Amount, left.Currency)})
	}
	return out
}
