// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// placeholderStops gives the immediate pre-load slider a midpoint at the goal's present monthly
// amount so a user can drag either left or right before the kernel's stops arrive.
const (
	placeholderStops = 101
	placeholderMid   = 50
)

type pendingDrag struct {
	goalID    string
	amount    int64
	hasAmount bool
	step      int
	settled   bool
}

// trial is the goal whose amount a month can be dragged, with everything the amounts would do. The
// page draws the slider at the present value at once and loads the stops after the first paint, or
// on the first touch, focus, or drag, whichever comes first.
type trial struct {
	// of is the goal that is chosen: the one in the address, or the first that gets money.
	of             rx.Getter[string]
	asked          *rx.Signal[bool]
	data           *design.Data[goals.Trial]
	stop           *rx.Signal[float64]
	placeholderVal *rx.Signal[float64]
	pending        *pendingDrag
	hadFocus       bool
}

func (p *page) tries(ctx context.Context) *trial {
	hasDeepLink := p.rc.Query(rx.Untracked(), tryKey) != "" || p.rc.Query(rx.Untracked(), withKey) != ""
	tr := &trial{
		asked:          rx.New(hasDeepLink),
		stop:           rx.New(0.0),
		placeholderVal: rx.New(float64(placeholderMid)),
	}
	tr.of = func(t *rx.Track) string {
		asked, first := p.rc.Query(t, tryKey), ""
		s, _ := p.data.Get(t)
		for _, row := range s.drawn() {
			switch {
			case !moving(row):
			case row.ID == asked:
				return asked
			case first == "":
				first = row.ID
			}
		}
		return first
	}
	tr.data = design.ReadBy(ctx, func(t *rx.Track) string {
		id := tr.of(t)
		if id == "" || !tr.asked.Get(t) {
			return ""
		}
		return id
	}, func(ctx context.Context, id string) (goals.Trial, error) {
		if id == "" {
			return goals.Trial{}, nil
		}
		return p.area.Trial(ctx, id)
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		id := tr.of(t)
		now, ok := tr.data.Get(t)
		if !ok || now.GoalID == "" || now.GoalID != id {
			return
		}
		if tr.pending != nil && tr.pending.goalID == id && len(now.Stops) > 0 {
			drag := tr.pending
			tr.pending = nil
			at := closestStop(now.Stops, drag)
			tr.stop.Set(float64(at))
			if drag.settled {
				p.put(map[string]string{tryKey: id, withKey: strconv.FormatInt(now.Stops[at].Monthly.Amount, 10)})
			}
			return
		}
		at := slices.IndexFunc(now.Stops, func(s goals.Stop) bool { return strconv.FormatInt(s.Monthly.Amount, 10) == p.rc.Query(t, withKey) })
		if at < 0 {
			at = now.Now
		}
		tr.stop.Set(float64(at))
	})
	return tr
}

func (tr *trial) request() {
	if !tr.asked.Peek() {
		tr.asked.Set(true)
	}
}

func closestStop(stops []goals.Stop, drag *pendingDrag) int {
	if !drag.hasAmount {
		return min(max((drag.step*(len(stops)-1)+(placeholderStops-1)/2)/(placeholderStops-1), 0), len(stops)-1)
	}
	best := 0
	bestDiff := stops[0].Monthly.Amount - drag.amount
	if bestDiff < 0 {
		bestDiff = -bestDiff
	}
	for i := 1; i < len(stops); i++ {
		diff := stops[i].Monthly.Amount - drag.amount
		if diff < 0 {
			diff = -diff
		}
		if diff < bestDiff {
			best, bestDiff = i, diff
		}
	}
	return best
}

// loaded returns the trial of the chosen goal, once it is there.
func (tr *trial) loaded(t *rx.Track) (goals.Trial, bool) {
	now, ok := tr.data.Get(t)
	return now, ok && now.GoalID != "" && now.GoalID == tr.of(t)
}

// at returns the amount the slider stands at.
func (tr *trial) at(t *rx.Track) (stop goals.Stop, ok bool) {
	now, loaded := tr.loaded(t)
	if i := int(tr.stop.Get(t)); loaded && i < len(now.Stops) {
		return now.Stops[i], true
	}
	return goals.Stop{}, false
}

// trying is the same while the amount is another one than today's.
func (tr *trial) trying(t *rx.Track) (goals.Stop, bool) {
	now, _ := tr.loaded(t)
	stop, ok := tr.at(t)
	return stop, ok && int(tr.stop.Get(t)) != now.Now
}

func placeholderAmount(row goals.Row, stop int) money.Money {
	var cur string
	var base int64
	if row.Monthly != nil {
		cur, base = row.Monthly.Currency, row.Monthly.Amount
	} else if row.Have != nil {
		cur = row.Have.Currency
	} else if row.Target != nil {
		cur = row.Target.Currency
	}
	if base <= 0 {
		return money.Zero(cur)
	}
	amt, err := money.MulDiv(base, int64(stop), int64(placeholderMid), money.RoundHalfAwayFromZero)
	if err != nil {
		return money.Zero(cur)
	}
	return money.New(max(amt, 0), cur)
}

func placeholderSays(row goals.Row, stop int) []design.Sentence {
	key := "web.goals.trial."
	amt := placeholderAmount(row, stop)
	parts := []design.Part{
		design.Word("goal", row.Name),
		design.Word("amount", design.AmountText(amt)),
		design.Word("short", ""),
		design.Figure("month", monthOf(row.Finish), design.Plain),
	}
	var out []design.Sentence
	if row.Finish.IsZero() {
		out = append(out, design.Say(key+"never", parts...))
	} else {
		out = append(out, design.Say(key+"month", parts...))
	}
	out = append(out, already(row)...)
	if row.Flat != nil && stop == placeholderMid {
		out = append(out, design.Say("web.goals.open.growth", design.Word("percent", design.Percent(row.Growth))))
		out = append(out, flat(row.Flat)...)
	}
	return out
}

// amounts stands under the chosen goal: its amount a month to drag, what that does, and the ways on.
func (p *page) amounts(ctx context.Context, id string) h.Node {
	goal := func(t *rx.Track) goals.Row {
		s, _ := p.data.Get(t)
		for _, row := range s.drawn() {
			if row.ID == id {
				return row
			}
		}
		return goals.Row{}
	}
	name := func(t *rx.Track) string { return goal(t).Name }
	count := func(t *rx.Track) int {
		now, ok := p.trial.loaded(t)
		if !ok {
			return -placeholderStops
		}
		return len(now.Stops)
	}
	requestNow := func(h.Event) { p.trial.request() }
	// Schedule loading after the first paint so opening never waits on Trial.
	if !p.trial.asked.Peek() {
		stopgap.AfterFirstPaint(ctx, p.trial.request)
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.Div(
				h.On("pointerdown", requestNow),
				h.On("focusin", func(h.Event) { p.trial.hadFocus = true; p.trial.request() }),
				h.On("focusout", func(h.Event) { p.trial.hadFocus = false }),
				h.On("keydown", requestNow),
				h.On("input", requestNow),
				// Another number of stops is another slider.
				h.Key(count, func(ctx context.Context, stops int) h.Node {
					switch {
					case stops == -placeholderStops:
						return p.placeholderSlider(ctx, id, goal)
					case stops == 0:
						return h.P(design.Say("web.goals.trial.bill", design.Word("goal", name(rx.Untracked()))).Nodes(ctx))
					}
					return h.Div(h.OnMount(func(context.Context, *h.ElRef) {
						if p.trial.hadFocus {
							stopgap.FocusByID("monthly")
						}
					}), design.WhatIf(ctx, design.WhatIfOpts{
						ID: "monthly", Label: kit.Msg("web.goals.trial.amount"), Value: p.trial.stop, Stops: stops,
						Format: func(i int) string {
							now, _ := p.trial.loaded(rx.Untracked())
							return design.AmountText(now.Stops[min(i, len(now.Stops)-1)].Monthly)
						},
						Says: func(t *rx.Track) []design.Sentence {
							stop, _ := p.trial.at(t)
							out := append(whatComes(name(t), id, stop), already(goal(t))...)
							if _, tried := p.trial.trying(t); !tried && goal(t).Flat != nil {
								out = append(out, design.Say("web.goals.open.growth", design.Word("percent", design.Percent(goal(t).Growth))))
								out = append(out, flat(goal(t).Flat)...)
							}
							return out
						},
						Settled: func(int) {
							stop, _ := p.trial.at(rx.Untracked())
							p.put(map[string]string{tryKey: id, withKey: strconv.FormatInt(stop.Monthly.Amount, 10)})
						},
					}))
				}),
			)
		},
		func(ctx context.Context) h.Node { return p.trialActions(ctx, id, goal) },
	}})
}

func (p *page) placeholderSlider(ctx context.Context, id string, goal rx.Getter[goals.Row]) h.Node {
	p.trial.placeholderVal.Set(float64(placeholderMid))
	recordDrag := func(v float64, settled bool) {
		row := goal(rx.Untracked())
		step := min(max(int(v+0.5), 0), placeholderStops-1)
		amt := placeholderAmount(row, step)
		p.trial.pending = &pendingDrag{
			goalID:    id,
			amount:    amt.Amount,
			hasAmount: row.Monthly != nil && row.Monthly.Amount > 0,
			step:      step,
			settled:   settled,
		}
		p.trial.request()
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		v := p.trial.placeholderVal.Get(t)
		if v != float64(placeholderMid) {
			recordDrag(v, false)
		}
	})
	return design.WhatIf(ctx, design.WhatIfOpts{
		ID: "monthly", Label: kit.Msg("web.goals.trial.amount"), Value: p.trial.placeholderVal, Stops: placeholderStops,
		Format: func(i int) string { return design.AmountText(placeholderAmount(goal(rx.Untracked()), i)) },
		Says: func(t *rx.Track) []design.Sentence {
			return placeholderSays(goal(t), min(max(int(p.trial.placeholderVal.Get(t)+0.5), 0), placeholderStops-1))
		},
		Settled: func(i int) { recordDrag(float64(i), true) },
	})
}

// trialActions keep the amount that is tried, or lead to the other things that can be done about the
// goal. Money that is free already gets it there sooner too, so setting it aside is one of them, and for
// a goal that pays off a debt a payment.
func (p *page) trialActions(ctx context.Context, id string, goal rx.Getter[goals.Row]) h.Node {
	button := func(id, key string, variant kit.Variant, do func()) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "trial-" + id, Size: kit.SizeSm}, Label: kit.Msg("web.goals." + key), Variant: variant, OnClick: do})
		}
	}
	canEdit := func(t *rx.Track) bool { s, _ := p.data.Get(t); return s.CanEdit }
	another := func(t *rx.Track) bool {
		stop, tried := p.trial.trying(t)
		return tried && canEdit(t) && stop.Monthly.IsPositive()
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(another, button("keep", "try.use", kit.Secondary, func() {
				stop, _ := p.trial.at(rx.Untracked())
				p.run(func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetPlan(ctx, id, &stop.Monthly) },
					kit.Msg("web.goals.try.used", with("goal", goal(rx.Untracked()).Name)))
			}))
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { _, tried := p.trial.trying(t); return tried },
				button("back", "trial.back", kit.Ghost, func() { p.put(map[string]string{withKey: ""}) }))
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return canEdit(t) && goal(t).Pays == nil },
				button("aside", "aside", kit.Ghost, func() { p.show(panel{verb: asideVerb, id: id}) }))
		},
		func(context.Context) h.Node {
			debt := func(t *rx.Track) string {
				if owed := goal(t).Pays; owed != nil && canEdit(t) {
					return owed.AccountID
				}
				return ""
			}
			return h.Key(debt, func(ctx context.Context, accountID string) h.Node {
				if accountID == "" {
					return h.Fragment()
				}
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "trial-pay", Size: kit.SizeSm}, Label: kit.Msg("web.goals.pay"), Variant: kit.Ghost, Href: payHref(accountID)})
			})
		},
		button("open", "trial.open", kit.Ghost, func() { p.openGoal(id) }),
	}})
}

// whatComes says when a goal is reached with an amount a month and what it does to the first of the
// other goals.
func whatComes(name, id string, stop goals.Stop) []design.Sentence {
	key := "web.goals.trial."
	out := reached(key, name, stop, stop.Ends[id])
	if len(stop.Moved) == 0 {
		return out
	}
	other := stop.Moved[0]
	parts := []design.Part{design.Word("goal", other.Goal), design.Word("month", monthOf(other.Finish)), design.Word("was", monthOf(other.Was))}
	switch {
	case other.Finish.IsZero():
		out = append(out, design.Say(key+"stops", parts...))
	case other.Was.IsZero():
		out = append(out, design.Say(key+"starts", parts...))
	default:
		out = append(out, design.Say(key+"moves", parts...))
	}
	if more := len(stop.Moved) - 1; more > 0 {
		out = append(out, design.SayCount(key+"more", more))
	}
	return out
}

// reached says the month a goal is reached in. When a usual month does not leave the amount, it also
// says what the amount would do if it were found.
func reached(key, name string, stop goals.Stop, end time.Time) []design.Sentence {
	o, month := stop.Outcome, monthOf(end)
	say := func(key string, month design.Part) design.Sentence {
		return design.Say(key, design.Word("goal", name), design.Word("amount", design.AmountText(stop.Monthly)), design.Word("short", textOf(o.TooMuch)), month)
	}
	inBold := design.Figure("month", month, design.Plain)
	switch found := monthOf(o.Finish); {
	case o.TooMuch != nil && found == month && !end.IsZero():
		return []design.Sentence{say(key+"anyway", inBold)}
	case o.TooMuch != nil && !o.Finish.IsZero():
		lacks := key + "lacks"
		if end.IsZero() {
			lacks += "All"
		}
		return []design.Sentence{say(key+"wanted", design.Word("month", found)), say(lacks, inBold)}
	case end.IsZero():
		return []design.Sentence{say(key+"never", inBold)}
	case o.Kind == goals.Sooner || o.Kind == goals.Later:
		out := say(key+string(o.Kind), inBold)
		out.Count, out.Plural = o.Months, true
		return []design.Sentence{out}
	}
	return []design.Sentence{say(key+"month", inBold)}
}
