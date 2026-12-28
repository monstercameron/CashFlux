// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// trial is the goal whose amount a month can be dragged, with everything the amounts would do.
// When Page already hands over Row.Stops (from the kernel's single stops rule), the page draws the
// slider at its final scale at once and loads Trial after the first paint, or on the first touch,
// focus, or drag. Until Trial answers, any moved amount shows a quiet "working it out" message
// with no finish date.
type trial struct {
	// of is the goal that is chosen: the one in the address, or the first that gets money.
	of             rx.Getter[string]
	pageData       *design.Data[sheet]
	asked          *rx.Signal[bool]
	data           *design.Data[goals.Trial]
	stop           *rx.Signal[float64]
	forGoal        string
	withSeen       string
	hasTrial       bool
	initializing   bool
	draggedGoal    string
	draggedAmount  money.Money
	draggedSettled bool
	hadFocus       bool
	// known and usual are the amounts and the one of today that the slider was last placed on.
	known []money.Money
	usual int
}

func (p *page) tries(ctx context.Context) *trial {
	hasDeepLink := p.rc.Query(rx.Untracked(), tryKey) != "" || p.rc.Query(rx.Untracked(), withKey) != ""
	tr := &trial{
		pageData: p.data,
		asked:    rx.New(hasDeepLink),
		stop:     rx.New(0.0),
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
	rx.WatchSync(ctx, func(t *rx.Track) { p.syncTrialStop(tr, t) })
	return tr
}

func (p *page) syncTrialStop(tr *trial, t *rx.Track) {
	id := tr.of(t)
	if id == "" {
		return
	}
	setStop := func(at int) {
		tr.initializing = true
		tr.stop.Set(float64(at))
		tr.initializing = false
	}
	with := p.rc.Query(t, withKey)
	row := tr.rowOf(t, id)
	now, loaded := tr.loaded(t)
	activeStops, defaultIdx := row.Stops, row.Now
	if loaded {
		activeStops, defaultIdx = stopAmounts(now.Stops), now.Now
	}
	defer func() { tr.known, tr.usual = activeStops, defaultIdx }()
	if tr.forGoal != id {
		tr.forGoal, tr.withSeen, tr.hasTrial, tr.draggedGoal, tr.draggedAmount, tr.draggedSettled = id, with, loaded, "", money.Money{}, false
		at := indexOfAmount(activeStops, with)
		if at < 0 {
			at = defaultIdx
		}
		setStop(at)
		return
	}
	if loaded && !tr.hasTrial {
		tr.hasTrial = true
		if tr.draggedGoal == id {
			target, settled := tr.draggedAmount, tr.draggedSettled
			tr.draggedGoal, tr.draggedSettled = "", false
			if at := slices.IndexFunc(now.Stops, func(s goals.Stop) bool { return s.Monthly == target }); at >= 0 {
				setStop(at)
				tr.withSeen = with
				if settled {
					p.put(map[string]string{tryKey: id, withKey: strconv.FormatInt(target.Amount, 10)})
				}
				return
			}
		}
		at := indexOfAmount(activeStops, with)
		if at < 0 {
			at = now.Now
		}
		setStop(at)
		tr.withSeen = with
		return
	}
	if tr.withSeen == with && (tr.usual != defaultIdx || !slices.Equal(tr.known, activeStops)) {
		// The amounts are others now, on a new day or after a change. The slider stays on today's, or on the one
		// that is being tried.
		at := defaultIdx
		if stood := int(tr.stop.Peek()); stood != tr.usual && stood >= 0 && stood < len(tr.known) {
			if same := slices.Index(activeStops, tr.known[stood]); same >= 0 {
				at = same
			}
		}
		setStop(at)
		return
	}
	if tr.withSeen != with {
		tr.withSeen = with
		at := indexOfAmount(activeStops, with)
		if at < 0 {
			at = defaultIdx
		}
		setStop(at)
	}
}

func stopAmounts(stops []goals.Stop) []money.Money {
	if len(stops) == 0 {
		return nil
	}
	out := make([]money.Money, len(stops))
	for i, s := range stops {
		out[i] = s.Monthly
	}
	return out
}

func indexOfAmount(stops []money.Money, raw string) int {
	if raw == "" || len(stops) == 0 {
		return -1
	}
	return slices.IndexFunc(stops, func(m money.Money) bool { return strconv.FormatInt(m.Amount, 10) == raw })
}

func (tr *trial) rowOf(t *rx.Track, id string) goals.Row {
	s, _ := tr.pageData.Get(t)
	for _, row := range s.drawn() {
		if row.ID == id {
			return row
		}
	}
	return goals.Row{}
}

func (tr *trial) request() {
	if !tr.asked.Peek() {
		tr.asked.Set(true)
	}
}

// loaded returns the trial of the chosen goal, once it is there.
func (tr *trial) loaded(t *rx.Track) (goals.Trial, bool) {
	now, ok := tr.data.Get(t)
	return now, ok && now.GoalID != "" && now.GoalID == tr.of(t)
}

// at returns the amount the slider stands at.
func (tr *trial) at(t *rx.Track) (stop goals.Stop, ok bool) {
	now, loaded := tr.loaded(t)
	if i := int(tr.stop.Get(t)); loaded && i >= 0 && i < len(now.Stops) {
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

func waitingSays(row goals.Row, stops []money.Money, index int) []design.Sentence {
	if len(stops) == 0 {
		if row.Monthly != nil {
			return []design.Sentence{design.Say("web.goals.trial.working", design.Word("amount", design.AmountText(*row.Monthly)))}
		}
		return nil
	}
	i := min(max(index, 0), len(stops)-1)
	amt := stops[i]
	if i == row.Now && (row.Monthly == nil || amt == *row.Monthly) {
		stop := goals.Stop{Monthly: amt, Outcome: row.NowOutcome}
		out := append(reached("web.goals.trial.", row.Name, stop, row.Finish), already(row)...)
		if row.Flat != nil {
			out = append(out, design.Say("web.goals.open.growth", design.Word("percent", design.Percent(row.Growth))))
			out = append(out, flat(row.Flat)...)
		}
		return out
	}
	return []design.Sentence{design.Say("web.goals.trial.working", design.Word("amount", design.AmountText(amt)))}
}

// amounts stands under the chosen goal: its amount a month to drag, what that does, and the ways on.
func (p *page) amounts(ctx context.Context, id string) h.Node {
	goal := func(t *rx.Track) goals.Row { return p.trial.rowOf(t, id) }
	name := func(t *rx.Track) string { return goal(t).Name }
	count := func(t *rx.Track) int {
		if now, ok := p.trial.loaded(t); ok {
			return len(now.Stops)
		}
		if stops := goal(t).Stops; len(stops) > 0 {
			return len(stops)
		}
		return -1
	}
	requestNow := func(h.Event) { p.trial.request() }
	// Schedule loading after the first paint so opening never waits on Trial.
	if !p.trial.asked.Peek() {
		stopgap.AfterFirstPaint(ctx, p.trial.request)
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		v := p.trial.stop.Get(t)
		if p.trial.initializing || p.trial.forGoal != id {
			return
		}
		if _, loaded := p.trial.loaded(t); loaded {
			return
		}
		stops := goal(t).Stops
		if len(stops) == 0 {
			return
		}
		i := min(max(int(v), 0), len(stops)-1)
		p.trial.draggedGoal = id
		p.trial.draggedAmount = stops[i]
		p.trial.draggedSettled = false
		p.trial.request()
	})
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.Div(
				h.On("pointerdown", requestNow),
				h.On("focusin", func(h.Event) { p.trial.hadFocus = true; p.trial.request() }),
				h.On("focusout", func(h.Event) { p.trial.hadFocus = false }),
				h.On("keydown", requestNow),
				h.On("input", requestNow),
				// Another number of stops is another slider. When Page includes Row.Stops, count
				// matches Trial.Stops from the first paint, so the slider never swaps or moves.
				h.Key(count, func(ctx context.Context, stops int) h.Node {
					return p.trialSlider(ctx, id, goal, name, stops)
				}),
			)
		},
		func(ctx context.Context) h.Node { return p.trialActions(ctx, id, goal) },
	}})
}

func (p *page) trialSlider(ctx context.Context, id string, goal rx.Getter[goals.Row], name rx.Getter[string], stops int) h.Node {
	switch {
	case stops < 0:
		return h.P(h.Key(func(t *rx.Track) string {
			row := goal(t)
			if row.Monthly == nil {
				return ""
			}
			return design.AmountText(*row.Monthly)
		}, func(ctx context.Context, _ string) h.Node {
			var parts []h.Item
			for _, s := range waitingSays(goal(rx.Untracked()), nil, 0) {
				parts = append(parts, s.Nodes(ctx), h.T(" "))
			}
			return h.Fragment(parts...)
		}))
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
			if now, ok := p.trial.loaded(rx.Untracked()); ok {
				return design.AmountText(now.Stops[min(i, len(now.Stops)-1)].Monthly)
			}
			rowStops := goal(rx.Untracked()).Stops
			return design.AmountText(rowStops[min(i, len(rowStops)-1)])
		},
		Says: func(t *rx.Track) []design.Sentence {
			if stop, ok := p.trial.at(t); ok {
				out := append(whatComes(name(t), id, stop), already(goal(t))...)
				if _, tried := p.trial.trying(t); !tried && goal(t).Flat != nil {
					out = append(out, design.Say("web.goals.open.growth", design.Word("percent", design.Percent(goal(t).Growth))))
					out = append(out, flat(goal(t).Flat)...)
				}
				return out
			}
			row := goal(t)
			return waitingSays(row, row.Stops, int(p.trial.stop.Get(t)))
		},
		Settled: func(i int) {
			if stop, ok := p.trial.at(rx.Untracked()); ok {
				p.put(map[string]string{tryKey: id, withKey: strconv.FormatInt(stop.Monthly.Amount, 10)})
				return
			}
			rowStops := goal(rx.Untracked()).Stops
			if len(rowStops) == 0 {
				return
			}
			amt := rowStops[min(max(i, 0), len(rowStops)-1)]
			p.trial.draggedGoal = id
			p.trial.draggedAmount = amt
			p.trial.draggedSettled = true
			p.trial.request()
			p.put(map[string]string{tryKey: id, withKey: strconv.FormatInt(amt.Amount, 10)})
		},
	}))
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
				func(ctx context.Context) h.Node {
					return design.Button(ctx, kit.ButtonOpts{
						Common: kit.Common{
							ID:        "trial-aside",
							Size:      kit.SizeSm,
							AriaLabel: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, "web.goals.aside.title", with("goal", goal(t).Name)) }),
						},
						Label:   kit.Msg("web.goals.aside"),
						Variant: kit.Ghost,
						OnClick: func() { p.show(panel{verb: asideVerb, id: id}) },
					})
				})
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
