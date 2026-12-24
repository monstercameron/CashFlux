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

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// mostSteps matches internal/kernel/allocation.mostSteps so the initial slider has the exact same
// stops before Trial loads on first interaction.
const mostSteps = 50

// trial is the place whose amount can be dragged, with every plan that would come of it. Trial is
// deferred until the person interacts with the slider or buttons (or the URL names a try/set),
// while previewStops renders the exact same slider geometry from Plan on frame 1 so nothing jumps.
type trial struct {
	// of is the place that is chosen: the one in the address, or the first that gets something.
	of           rx.Getter[string]
	armed        *rx.Signal[bool]
	data         *design.Data[tried]
	stop         *rx.Signal[float64]
	pendingStep  int
	pendingPlace string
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
	tr := &trial{armed: rx.New(false), stop: rx.New(0.0)}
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
		if !tr.armed.Get(t) && p.rc.Query(t, tryKey) == "" && p.rc.Query(t, fixedKey) == "" {
			return tryAsk{}
		}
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
		now, ok := tr.loaded(t)
		if ok {
			if tr.pendingStep != 0 && (tr.pendingPlace == "" || tr.pendingPlace == now.PlaceID) {
				step := tr.pendingStep
				tr.pendingStep, tr.pendingPlace = 0, ""
				tr.stop.Set(float64(min(max(now.Now+step, 0), len(now.Stops)-1)))
				rx.After(ctx, 0, p.settle)
				return
			}
			at := now.Now
			cur := tr.data.Peek().ask.amount.Currency
			if amount, has := picked(p.rc.Query(t, fixedKey), cur)[now.PlaceID]; has {
				if i := slices.IndexFunc(now.Stops, func(s allocation.Stop) bool { return s.Amount == amount }); i >= 0 {
					at = i
				} else {
					// Keep the exact amount the person set; never snap it to another stop.
					return
				}
			}
			tr.stop.Set(float64(at))
			return
		}
		if !tr.armed.Get(t) {
			s, _ := p.data.Get(t)
			if _, nowIdx := previewStops(s, tr.of(t)); nowIdx >= 0 {
				tr.stop.Set(float64(nowIdx))
			}
		}
	})
	return tr
}

func (tr *trial) arm() {
	if !tr.armed.Peek() {
		tr.armed.Set(true)
	}
}

func unitOf(code string) int64 {
	one := int64(1)
	for range currency.Decimals(code) {
		one *= 10
	}
	return one
}

// previewStops mirrors allocation.Trial's stop list using Plan alone so the slider renders at its
// final size and value on frame 1 without running Trial before the person touches it.
func previewStops(s sheet, id string) ([]money.Money, int) {
	if s.Amount == nil || id == "" {
		return nil, -1
	}
	place := s.find(id)
	if place == nil || place.Gets == nil {
		return nil, -1
	}
	code := s.Amount.Currency
	top := s.Amount.Amount
	for otherID, other := range s.ask.Fixed {
		if otherID != id && other.Currency == code {
			top -= max(other.Amount, 0)
		}
	}
	if place.Most != nil && place.Most.Currency == code && place.Most.Amount < top {
		top = place.Most.Amount
	}
	if top <= 0 {
		return nil, -1
	}
	now := place.Gets.Amount
	raw := []int64{0, now, top}
	step := money.RoundStep(top, unitOf(code), mostSteps)
	for n := int64(1); n <= top/step; n++ {
		raw = append(raw, n*step)
	}
	slices.Sort(raw)
	raw = slices.Compact(raw)
	if len(raw) <= 1 {
		return nil, -1
	}
	out := make([]money.Money, len(raw))
	nowIdx := 0
	for i, a := range raw {
		out[i] = money.New(a, code)
		if a == now {
			nowIdx = i
		}
	}
	return out, nowIdx
}

// stopList returns the authoritative Trial stops once loaded, otherwise previewStops from Plan.
func (p *page) stopList(t *rx.Track) (placeID string, amounts []money.Money, nowIdx int) {
	if now, ok := p.trial.loaded(t); ok {
		out := make([]money.Money, len(now.Stops))
		for i, st := range now.Stops {
			out[i] = st.Amount
		}
		return now.PlaceID, out, now.Now
	}
	s, _ := p.data.Get(t)
	id := p.trial.of(t)
	out, idx := previewStops(s, id)
	return id, out, idx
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

// step moves the slider and keeps the amount it comes to. If Trial has not loaded yet, the step is
// queued and applied as soon as the authoritative kernel stops arrive.
func (p *page) step(by int) {
	now, ok := p.trial.loaded(rx.Untracked())
	if !ok {
		p.trial.pendingStep += by
		p.trial.pendingPlace = p.trial.of(rx.Untracked())
		p.trial.arm()
		return
	}
	p.trial.stop.Set(float64(min(max(int(p.trial.stop.Peek())+by, 0), len(now.Stops)-1)))
	p.settle()
}

// settle writes the exact amount of the slider to the address, or takes it out where it is what
// the place gets anyway. Before Trial arrives it writes the exact preview stop amount (never
// snapping to another stop) and clears any stale pending step when returned to the starting stop.
func (p *page) settle() {
	id, list, nowIdx := p.stopList(rx.Untracked())
	if len(list) <= 1 || id == "" {
		return
	}
	i := min(max(int(p.trial.stop.Peek()), 0), len(list)-1)
	p.trial.pendingStep, p.trial.pendingPlace = 0, ""
	var amount *money.Money
	if i != nowIdx {
		chosen := list[i]
		amount = &chosen
	}
	p.trial.arm()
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
		id, list, _ := p.stopList(t)
		if len(list) <= 1 {
			return shape{}
		}
		return shape{id, len(list)}
	}, func(ctx context.Context, at shape) h.Node {
		if at.stops == 0 {
			return h.Fragment()
		}
		arm := func(h.Event) { p.trial.arm() }
		return h.Div(
			h.On("pointerdown", arm),
			h.On("focusin", arm),
			h.On("keydown", arm),
			widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return p.slider(ctx, at.place, at.stops) },
				func(ctx context.Context) h.Node { return p.amountActions(ctx, at.place) },
			}}),
		)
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
			_, list, _ := p.stopList(rx.Untracked())
			if len(list) == 0 {
				return ""
			}
			return design.FullAmount(list[min(max(i, 0), len(list)-1)])
		},
		Says: func(t *rx.Track) []design.Sentence {
			// Do not show the baseline split's sentence for a dragged stop before Trial answers.
			if _, loaded := p.trial.loaded(t); !loaded {
				if _, list, nowIdx := p.stopList(t); len(list) > 1 && int(p.trial.stop.Get(t)) != nowIdx {
					return []design.Sentence{design.Say("web.allocate.part.working")}
				}
			}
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
		_, list, _ := p.stopList(t)
		return int(p.trial.stop.Get(t)), len(list) - 1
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
