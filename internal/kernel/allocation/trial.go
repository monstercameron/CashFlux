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

// Stops returns the candidate amounts for placeID given the current Plan, fixed amounts, and one
// major unit of the plan currency, along with the index of what placeID currently gets.
// It returns nil, -1 when there is no amount, the place cannot be found, or only one stop exists.
func (p Plan) Stops(placeID string, fixed map[string]money.Money, one int64) ([]money.Money, int) {
	if p.Amount == nil || placeID == "" {
		return nil, -1
	}
	at := slices.IndexFunc(p.Places, func(pl Place) bool { return pl.ID == placeID })
	if at < 0 || p.Places[at].Gets == nil {
		return nil, -1
	}
	place := p.Places[at]
	code := p.Amount.Currency
	top := p.Amount.Amount
	for otherID, other := range fixed {
		if otherID == placeID || other.Currency != code {
			continue
		}
		var err error
		if top, err = money.Sub(top, max(other.Amount, 0)); err != nil {
			return nil, -1
		}
	}
	if place.Most != nil && place.Most.Currency == code && place.Most.Amount < top {
		top = place.Most.Amount
	}
	raw := stops(place.Gets.Amount, top, one)
	if len(raw) <= 1 {
		return nil, -1
	}
	out := make([]money.Money, len(raw))
	nowIdx := 0
	for i, a := range raw {
		out[i] = money.New(a, code)
		if a == place.Gets.Amount {
			nowIdx = i
		}
	}
	return out, nowIdx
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
