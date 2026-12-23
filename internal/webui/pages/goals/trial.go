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
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// trial is the goal whose amount a month can be dragged, with everything the amounts would do. The
// kernel has worked out every stop, so the picture follows the hand at once.
type trial struct {
	// of is the goal that is chosen: the one in the address, or the first that gets money.
	of   rx.Getter[string]
	data *design.Data[goals.Trial]
	stop *rx.Signal[float64]
}

func (p *page) tries(ctx context.Context) *trial {
	tr := &trial{stop: rx.New(0.0)}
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
	tr.data = design.ReadBy(ctx, tr.of, func(ctx context.Context, id string) (goals.Trial, error) {
		if id == "" {
			return goals.Trial{}, nil
		}
		return p.area.Trial(ctx, id)
	})
	rx.WatchSync(ctx, func(t *rx.Track) {
		now, _ := tr.data.Get(t)
		at := slices.IndexFunc(now.Stops, func(s goals.Stop) bool { return strconv.FormatInt(s.Monthly.Amount, 10) == p.rc.Query(t, withKey) })
		if at < 0 {
			at = now.Now
		}
		tr.stop.Set(float64(at))
	})
	return tr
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
			return -1
		}
		return len(now.Stops)
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			// Another number of stops is another slider.
			return h.Key(count, func(ctx context.Context, stops int) h.Node {
				switch stops {
				case -1:
					return h.Fragment()
				case 0:
					return h.P(design.Say("web.goals.trial.bill", design.Word("goal", name(rx.Untracked()))).Nodes(ctx))
				}
				return design.WhatIf(ctx, design.WhatIfOpts{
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
				})
			})
		},
		func(ctx context.Context) h.Node { return p.trialActions(ctx, id, goal) },
	}})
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
