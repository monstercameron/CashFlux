// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package goals_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

type gatedTrial struct {
	goals.API
	release   chan struct{}
	called    chan struct{}
	withStops bool
	stops     []goals.Stop
	now       int
}

func (g gatedTrial) Page(ctx context.Context, view goals.View) (goals.Page, error) {
	out, err := g.API.Page(ctx, view)
	if g.withStops && len(out.Groups) > 0 && len(out.Groups[0].Rows) > 0 {
		amounts := make([]money.Money, len(g.stops))
		for i, s := range g.stops {
			amounts[i] = s.Monthly
		}
		out.Groups[0].Rows[0].Stops = amounts
		out.Groups[0].Rows[0].Now = g.now
		if g.now >= 0 && g.now < len(g.stops) {
			out.Groups[0].Rows[0].NowOutcome = g.stops[g.now].Outcome
		}
	}
	return out, err
}

func (g gatedTrial) Trial(ctx context.Context, id string) (goals.Trial, error) {
	select {
	case <-g.called:
	default:
		close(g.called)
	}
	<-g.release
	if g.withStops {
		return goals.Trial{GoalID: id, Now: g.now, Stops: g.stops}, nil
	}
	return g.API.Trial(ctx, id)
}

func oddTrialStops() []goals.Stop {
	mk := func(amount int64, kind goals.OutcomeKind, months int, end time.Time) goals.Stop {
		ends := map[string]time.Time{"roof": day(2027, 9, 1)}
		if !end.IsZero() {
			ends["boat"] = end
		}
		return goals.Stop{Monthly: usd(amount), Outcome: goals.Outcome{Kind: kind, Months: months, Finish: end}, Ends: ends}
	}
	return []goals.Stop{
		mk(0, goals.Never, 0, time.Time{}),
		mk(100_00, goals.Same, 0, day(2027, 8, 1)),
		mk(146_00, goals.Sooner, 2, day(2027, 6, 1)),
		mk(200_00, goals.Sooner, 4, day(2027, 4, 1)),
		mk(300_00, goals.Sooner, 5, day(2027, 3, 1)),
	}
}

func TestQuickDragBeforeTrialArrivesKeepsExactAmount(t *testing.T) {
	stops := oddTrialStops()
	cases := []struct {
		name        string
		stopIndex   int
		wantAmount  string
		wantSaved   int64
		canSave     bool
		wantAfter   string
		wantWayBoat string
	}{
		{"zero", 0, "$0", 0, false, "With $0 a month, Boat has no finish date yet.", "No monthly amount set"},
		{"odd amount", 2, "$146", 146_00, true, "With $146 a month, Boat is reached in June 2027, 2 months sooner.", "Jun 2027"},
		{"maximum", 4, "$300", 300_00, true, "With $300 a month, Boat is reached in March 2027, 5 months sooner.", "Mar 2027"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gate := gatedTrial{
				release:   make(chan struct{}),
				called:    make(chan struct{}),
				withStops: true,
				stops:     stops,
				now:       1,
			}
			s := open(t, "/goals", func(f *fake) {
				gate.API = share{f.API, day(2027, 6, 1)}
				f.API = gate
			})
			// Immediately shows baseline sentence from Page without waiting for Trial.
			s.sees("With $100 a month, Boat is reached in August 2027.")
			// Drag to the target stop before Trial responds.
			s.Find("slider", "Amount a month").Input(strconv.Itoa(tc.stopIndex))
			// While Trial has not answered: show exact amount and quiet working text, NO finish date.
			s.sees("With " + tc.wantAmount + " a month, working it out…")
			s.lacks("With " + tc.wantAmount + " a month, Boat")
			s.lacks("reached in")
			// Release Trial; shown amount, saved amount, and set amount must all match.
			close(gate.release)
			s.wayNamed("boat", tc.wantWayBoat)
			s.sees(tc.wantAfter)
			if got, _ := s.Find("slider", "Amount a month").Attr("value"); got != strconv.Itoa(tc.stopIndex) {
				t.Fatalf("slider value=%q, want %q", got, strconv.Itoa(tc.stopIndex))
			}
			if tc.canSave {
				s.Press("button", "Use this amount")
				s.WaitFor("the command", s.api.called("plan boat"))
				if got := given[*money.Money](t, s.api); *got != usd(tc.wantSaved) {
					t.Fatalf("saved %v, want %v", got, usd(tc.wantSaved))
				}
			} else {
				s.lacks("Use this amount")
			}
		})
	}
}

func TestDragAwayAndBackBeforeTrialArrivesKeepsNow(t *testing.T) {
	gate := gatedTrial{
		release:   make(chan struct{}),
		called:    make(chan struct{}),
		withStops: true,
		stops:     oddTrialStops(),
		now:       1,
	}
	s := open(t, "/goals", func(f *fake) {
		gate.API = share{f.API, day(2027, 6, 1)}
		f.API = gate
	})
	s.sees("With $100 a month, Boat is reached in August 2027.")
	slider := s.Find("slider", "Amount a month")
	slider.Input("4")
	s.sees("With $300 a month, working it out…")
	slider.Input("1")
	s.sees("With $100 a month, Boat is reached in August 2027.")
	close(gate.release)
	s.wayNamed("boat", "Aug 2027")
	s.sees("With $100 a month, Boat is reached in August 2027.")
}

func TestNoRowStopsBeforeTrialShowsWorkingWithoutSlider(t *testing.T) {
	gate := gatedTrial{release: make(chan struct{}), called: make(chan struct{})}
	s := open(t, "/goals", func(f *fake) {
		gate.API = share{f.API, day(2027, 6, 1)}
		f.API = gate
	})
	s.sees("With $100 a month, working it out…")
	s.lacks("With $100 a month, Boat")
	s.lacks("reached in")
	if got := s.QueryAll(`[role="slider"], input[type="range"]`); len(got) != 0 {
		t.Fatalf("expected no slider before Trial when Row.Stops is empty, got %d", len(got))
	}
	close(gate.release)
	s.wayNamed("boat", "Aug 2027")
	s.sees("With $100 a month, Boat is reached in August 2027.")
}

func TestDeferredTrialDoesNotBlockInitialOpen(t *testing.T) {
	gate := gatedTrial{
		release:   make(chan struct{}),
		called:    make(chan struct{}),
		withStops: true,
		stops:     oddTrialStops(),
		now:       1,
	}
	s := open(t, "/goals", func(f *fake) {
		gate.API = share{f.API, day(2027, 6, 1)}
		f.API = gate
	})
	s.sees("Boat")
	s.sees("With $100 a month, Boat is reached in August 2027.")
	select {
	case <-gate.called:
	case <-time.After(2 * time.Second):
		t.Fatal("Trial was not requested after mount")
	}
	close(gate.release)
	s.wayNamed("boat", "Aug 2027")
	if !strings.Contains(s.way("boat"), "Aug 2027") {
		t.Fatalf("unexpected boat way: %q", s.way("boat"))
	}
}

func TestBehindGoalShowsSettledShortfallSentenceBeforeTrialArrives(t *testing.T) {
	short := usd(40_00)
	stops := []goals.Stop{
		{Monthly: usd(0), Outcome: goals.Outcome{Kind: goals.Never}, Ends: map[string]time.Time{"roof": day(2027, 9, 1)}},
		{
			Monthly: usd(100_00),
			Outcome: goals.Outcome{Kind: goals.Same, Finish: day(2027, 5, 1), Before: day(2027, 5, 1), TooMuch: &short},
			Ends:    map[string]time.Time{"boat": day(2027, 8, 1), "roof": day(2027, 9, 1)},
		},
	}
	gate := gatedTrial{
		release:   make(chan struct{}),
		called:    make(chan struct{}),
		withStops: true,
		stops:     stops,
		now:       1,
	}
	s := open(t, "/goals", func(f *fake) {
		gate.API = share{f.API, day(2027, 6, 1)}
		f.API = gate
	})
	// Before Trial responds, waitingSays must already render the shortfall wording so Trial arrival
	// does not add a second sentence and push the slider and goal rows down (F-9).
	s.sees("With $100 a month, Boat would be reached in May 2027.")
	s.sees("After bills, spending, and debt payments, future months come up $40 short, pushing it to August 2027.")
	close(gate.release)
	s.wayNamed("boat", "Aug 2027")
	s.sees("With $100 a month, Boat would be reached in May 2027.")
	s.sees("After bills, spending, and debt payments, future months come up $40 short, pushing it to August 2027.")
}
