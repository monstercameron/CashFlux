// SPDX-License-Identifier: MIT

package allocation

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// mostSteps is how many round steps a trial has. Nothing, what the place gets now and the most it can
// take can come on top.
const mostSteps = 50

func (s service) Trial(ctx context.Context, ask Ask, placeID string) (Trial, error) {
	return query(ctx, s, func(b *book, nowTime time.Time) (Trial, error) {
		out := Trial{PlaceID: placeID}
		ask.Fixed = maps.Clone(ask.Fixed)
		delete(ask.Fixed, placeID)
		ready, err := b.ready(nowTime, ask)
		if err != nil {
			return out, err
		}
		need, err := b.goalNeed(ask.MemberID)
		if err != nil {
			return Trial{}, err
		}
		shared := &fillShared{need: need}
		now, err := b.fill(*ready, ask)
		if err != nil || now.plan.Amount == nil {
			return out, err
		}
		shared.compare = now.plan.Compare
		shared.close = now.plan.Close
		at := slices.IndexFunc(now.places, func(c candidate) bool { return c.ID == placeID })
		if at < 0 {
			return out, nil
		}
		top := now.plan.Amount.Amount
		for _, other := range ask.Fixed {
			if top, err = money.Sub(top, max(other.Amount, 0)); err != nil {
				return out, err
			}
		}
		code := now.plan.Amount.Currency
		if ask.Fixed == nil {
			ask.Fixed = map[string]money.Money{}
		}
		for i, amount := range stops(now.gets[at], min(top, now.places[at].most), b.Rates.TwoDecimals.Whole(code)) {
			ask.Fixed[placeID] = money.New(amount, code)
			d, err := b.fillWith(*ready, ask, shared)
			if err != nil {
				return Trial{}, err
			}
			if amount == now.gets[at] {
				out.Now = i
			}
			out.Stops = append(out.Stops, Stop{Amount: ask.Fixed[placeID], Plan: s.seen(d)})
		}
		return out, nil
	})
}

// stops returns the amounts to try, from nothing to top in round steps of units, with now and top among
// them. There are none when nothing can be given.
func stops(now, top, one int64) []int64 {
	if top <= 0 {
		return nil
	}
	amounts := []int64{0, now, top}
	step := money.RoundStep(top, one, mostSteps)
	for n := int64(1); n <= top/step; n++ {
		amounts = append(amounts, n*step)
	}
	slices.Sort(amounts)
	return slices.Compact(amounts)
}
