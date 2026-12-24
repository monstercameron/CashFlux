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

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// trial is the place whose amount can be dragged, with every plan that would come of it. The kernel
// has worked out every stop, so picture and amounts follow the hand at once.
type trial struct {
	// of is the place that is chosen: the one in the address, or the first that gets something.
	of   rx.Getter[string]
	data *design.Data[tried]
	stop *rx.Signal[float64]
}

// tryAsk is what a trial depends on: the split without the amount of its own place, so that letting
// go of the slider asks for nothing new.
type tryAsk struct {
	place, account, member, fixed string
	amount                        money.Money
}

type tried struct {
	ask tryAsk
	allocation.Trial
}

func (p *page) tries(ctx context.Context) *trial {
	tr := &trial{stop: rx.New(0.0)}
	tr.of = func(t *rx.Track) string {
		s, _ := p.data.Get(t)
		if asked := p.rc.Query(t, tryKey); s.find(asked) != nil {
			return asked
		}
		if places := takers(s.Plan); len(places) > 0 {
			return places[0].ID
		}
		return ""
	}
	asks := func(t *rx.Track) tryAsk {
		s, _ := p.data.Get(t)
		id := tr.of(t)
		if s.Amount == nil || id == "" {
			return tryAsk{}
		}
		return tryAsk{id, s.ask.FromAccountID, s.ask.MemberID, choosing(s.look.fixed, id, nil), *s.Amount}
	}
	tr.data = design.ReadBy(ctx, asks, func(ctx context.Context, at tryAsk) (tried, error) {
		if at.place == "" {
			return tried{}, nil
		}
		ask := allocation.Ask{Amount: &at.amount, FromAccountID: at.account, MemberID: at.member, Fixed: picked(at.fixed, at.amount.Currency)}
		out, err := p.area.Trial(ctx, ask, at.place)
		return tried{at, out}, err
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		now, _ := tr.data.Get(t)
		at := now.Now
		if amount, ok := picked(p.rc.Query(t, fixedKey), now.ask.amount.Currency)[now.PlaceID]; ok {
			if i := slices.IndexFunc(now.Stops, func(s allocation.Stop) bool { return s.Amount == amount }); i >= 0 {
				at = i
			}
		}
		tr.stop.Set(float64(at))
	})
	return tr
}

// loaded returns the trial of the chosen place, once it is there and has something to drag.
func (tr *trial) loaded(t *rx.Track) (allocation.Trial, bool) {
	now, _ := tr.data.Get(t)
	return now.Trial, len(now.Stops) > 1 && now.PlaceID == tr.of(t)
}

// at returns the stop the slider stands at.
func (tr *trial) at(t *rx.Track) (stop allocation.Stop, ok bool) {
	now, loaded := tr.loaded(t)
	if i := int(tr.stop.Get(t)); loaded && i >= 0 && i < len(now.Stops) {
		return now.Stops[i], true
	}
	return allocation.Stop{}, false
}

// trying is the same while the slider is somewhere else than where it began.
func (tr *trial) trying(t *rx.Track) (allocation.Stop, bool) {
	now, _ := tr.loaded(t)
	stop, ok := tr.at(t)
	return stop, ok && int(tr.stop.Get(t)) != now.Now
}

// step moves the slider and keeps the amount it comes to.
func (p *page) step(by int) {
	now, ok := p.trial.loaded(rx.Untracked())
	if !ok {
		return
	}
	p.trial.stop.Set(float64(min(max(int(p.trial.stop.Peek())+by, 0), len(now.Stops)-1)))
	p.settle()
}

// settle writes the amount of the slider to the address, or takes it out where it is what the place
// gets anyway.
func (p *page) settle() {
	stop, ok := p.trial.at(rx.Untracked())
	if !ok {
		return
	}
	var amount *money.Money
	if _, moved := p.trial.trying(rx.Untracked()); moved {
		amount = &stop.Amount
	}
	id := p.trial.of(rx.Untracked())
	p.put(map[string]string{tryKey: id, fixedKey: choosing(p.rc.Query(rx.Untracked(), fixedKey), id, amount)})
}

// amounts is the chosen place with its amount to drag, why it comes where it does, and the ways on.
func (p *page) amounts(ctx context.Context) h.Node {
	type shape struct {
		place string
		stops int
	}
	// Another place, or another number of stops, is another slider.
	return h.Key(func(t *rx.Track) shape {
		now, ok := p.trial.loaded(t)
		if !ok {
			return shape{}
		}
		return shape{now.PlaceID, len(now.Stops)}
	}, func(ctx context.Context, at shape) h.Node {
		if at.stops == 0 {
			return h.Fragment()
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return p.slider(ctx, at.place, at.stops) },
			func(ctx context.Context) h.Node { return p.amountActions(ctx, at.place) },
		}})
	})
}

func (p *page) slider(ctx context.Context, id string, stops int) h.Node {
	place := func(t *rx.Track) allocation.Place {
		if found := p.shown(t).find(id); found != nil {
			return *found
		}
		return allocation.Place{}
	}
	return design.WhatIf(ctx, design.WhatIfOpts{
		ID: "part", Label: kit.Fn(func(t *rx.Track) string { return place(t).Name }), Value: p.trial.stop, Stops: stops,
		Format: func(i int) string {
			now, ok := p.trial.loaded(rx.Untracked())
			if !ok {
				return ""
			}
			return design.FullAmount(now.Stops[min(i, len(now.Stops)-1)].Amount)
		},
		Says: func(t *rx.Track) []design.Sentence {
			s, now := p.shown(t), place(t)
			return append([]design.Sentence{reason(ctx, s, now)}, does(now)...)
		},
		Settled: func(int) { p.settle() },
	})
}

// amountActions move the amount by one stop, for whoever does not drag, and lead away from it.
func (p *page) amountActions(ctx context.Context, id string) h.Node {
	name := p.data.Peek().find(id)
	if name == nil {
		return h.Fragment()
	}
	at := func(t *rx.Track) (stop, last int) {
		now, _ := p.trial.loaded(t)
		return int(p.trial.stop.Get(t)), len(now.Stops) - 1
	}
	word := i18n.Str("place", name.Name)
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "part-less", AriaLabel: kit.Msg("web.allocate.part.less", word), Disabled: func(t *rx.Track) bool { stop, _ := at(t); return stop <= 0 }},
				Icon:   "−", IconOnly: true, Variant: kit.Outline, OnClick: func() { p.step(-1) },
			})
		},
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "part-more", AriaLabel: kit.Msg("web.allocate.part.more", word), Disabled: func(t *rx.Track) bool { stop, last := at(t); return stop >= last }},
				Icon:   "+", IconOnly: true, Variant: kit.Outline, OnClick: func() { p.step(1) },
			})
		},
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "part-why"}, Label: kit.Msg("web.allocate.part.why"), Variant: kit.Ghost, OnClick: func() { p.open(id) }})
		},
		// It is always there: if it came with the first change, it would push the picture down under the finger.
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "part-back", Disabled: func(t *rx.Track) bool { return p.look(t).fixed == "" }},
				Label:  kit.Msg("web.allocate.part.back"), Variant: kit.Ghost, OnClick: p.startAgain,
			})
		},
	}})
}

// startAgain forgets the amounts somebody chose.
func (p *page) startAgain() { p.put(map[string]string{fixedKey: ""}) }
