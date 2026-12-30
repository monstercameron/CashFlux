// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package goals_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

// share is a household with two goals that want the same money: what one gets, the other lacks.
type share struct {
	goals.API
	most time.Time // the end of the boat with the most a month
}

func (a share) Page(ctx context.Context, view goals.View) (goals.Page, error) {
	out, err := a.API.Page(ctx, view)
	row := func(id, name string, finish time.Time) goals.Row {
		have, target, monthly := usd(300_00), usd(1200_00), usd(100_00)
		return goals.Row{ID: id, Name: name, Measure: goals.Money, Standing: goals.OnTrack, Have: &have, Target: &target, Monthly: &monthly, Finish: finish, Percent: 25,
			Since: day(2026, 6, 1), Day: day(2027, 12, 1), Reading: goals.Reading{Kind: goals.ReadsMonth, Amount: monthly}}
	}
	out.Concerns = nil
	out.Groups = []goals.Group{{Kind: goals.TrackGroup, Rows: []goals.Row{row("boat", "Boat", day(2027, 8, 1)), row("roof", "Roof", day(2027, 9, 1))}}}
	return out, err
}

func (a share) Trial(_ context.Context, id string) (goals.Trial, error) {
	stop := func(amount int64, kind goals.OutcomeKind, months int, end time.Time) goals.Stop {
		return goals.Stop{Monthly: usd(amount), Outcome: goals.Outcome{Kind: kind, Months: months, Finish: end}, Ends: map[string]time.Time{"boat": end, "roof": day(2027, 9, 1)}}
	}
	never := stop(0, goals.Never, 0, time.Time{})
	delete(never.Ends, "boat")
	more := stop(200_00, goals.Sooner, 4, day(2027, 4, 1))
	more.Ends["roof"] = day(2028, 1, 1)
	more.Moved = []goals.Moved{{GoalID: "roof", Goal: "Roof", Was: day(2027, 9, 1), Finish: day(2028, 1, 1)}}
	most := stop(300_00, goals.Sooner, 5, day(2027, 3, 1))
	most.Ends["boat"] = a.most
	over := usd(100_00)
	most.Outcome.TooMuch = &over
	return goals.Trial{GoalID: id, Now: 1, Stops: []goals.Stop{never, stop(100_00, goals.Same, 0, day(2027, 8, 1)), more, most}}, nil
}

func (a share) SetPlan(context.Context, string, *money.Money) (kernel.Receipt, error) {
	return kernel.Receipt{}, nil
}

func sharing(f *fake) { f.API = share{f.API, day(2027, 6, 1)} }

func (s screen) way(id string) string {
	var out string
	for _, el := range s.QueryAll(`[data-way="` + id + `"]`) {
		out += el.Text()
	}
	return out
}

func (s screen) wayNamed(id, want string) {
	s.WaitFor(id+" with "+want, func() bool { return strings.Contains(s.way(id), want) })
}

// press presses the first element that fits, once it is there.
func (s screen) press(selector string) {
	s.WaitFor(selector, func() bool { return len(s.QueryAll(selector)) > 0 })
	s.User.Click(s.QueryAll(selector)[0])
}

func TestDraggingMovesTheEnds(t *testing.T) {
	s := open(t, "/goals", sharing)
	s.sees("With $100 a month, Boat is reached in August 2027.")
	s.wayNamed("boat", "Aug 2027")
	slider := s.Find("slider", "Amount a month")
	slider.Input("2") // still in the hand: nothing is let go
	s.wayNamed("boat", "Apr 2027")
	s.wayNamed("roof", "Jan 2028")
	s.sees("With $200 a month, Boat is reached in April 2027, 4 months sooner.", "Roof moves from September 2027 to January 2028.")
	slider = s.Find("slider", "Amount a month")
	slider.Input("0")
	s.wayNamed("boat", "No monthly amount set")
	s.sees("With $0 a month, Boat has no finish date yet.")
}

func TestGrowthIsAHope(t *testing.T) {
	flat := usd(120_00)
	s := open(t, "/goals", sharing, func(f *fake) {
		f.edit = func(p *goals.Page) { p.Groups[0].Rows[0].Growth, p.Groups[0].Rows[0].Flat = 500, &flat }
	})
	const without = "This counts 5% growth in a whole year. Without growth it takes $120 a month."
	s.sees("Boat is reached in August 2027. " + without)
	s.Find("slider", "Amount a month").Input("2") // an amount of one's own counts on nothing
	s.lacks(without)

	s = open(t, "/goals?open=emergency", func(f *fake) { f.editGoal = func(g *goals.Goal) { g.Flat = &flat } })
	s.drawerSays("This counts 4.25% growth in a whole year.")
	s.drawerSays("Without growth it takes $120 a month.")
	s = open(t, "/goals?open=new", func(f *fake) {
		f.outcome = func(o *goals.Outcome) { *o = goals.Outcome{Monthly: pointer(usd(100_00)), Flat: &flat} }
	})
	s.drawerSays("That is $100 a month.")
	s.drawerSays("Without growth it takes $120 a month.")
}

func TestGrowthIsARiskForACloseGoal(t *testing.T) {
	const help, risk = "Leave it empty for money that earns nothing.", "Growth is a risk over so short a time: it can also be a loss."
	s := open(t, "/goals?edit=emergency")
	s.drawerSays(help)
	s = open(t, "/goals?edit=emergency", func(f *fake) { f.outcome = func(o *goals.Outcome) { o.GrowthRisky = true } })
	s.drawerSays(risk)
	s.lacks(help)
}

func TestKeepingAnAmount(t *testing.T) {
	s := open(t, "/goals?try=boat&with=20000", sharing)
	s.sees("With $200 a month, Boat is reached in April 2027")
	s.Press("button", "Use this amount")
	s.WaitFor("the command", s.api.called("plan boat"))
	if got := given[*money.Money](t, s.api); *got != usd(200_00) {
		t.Errorf("saved %v", got)
	}
	s.sees("Boat has a new monthly amount")
}

func TestBackToNow(t *testing.T) {
	s := open(t, "/goals?try=boat&with=30000", sharing)
	s.sees("With $300 a month, Boat would be reached in March 2027. After bills, spending, and debt payments, future months come up $100 short, pushing it to June 2027.")
	s.Press("button", "Back to now")
	s.sees("With $100 a month, Boat is reached in August 2027.")
	s.lacks("Use this amount")
}

// TestWhatAMonthDoesNotLeave covers amounts that a usual month does not leave: the page says what they
// would do and what becomes of the goal.
func TestWhatAMonthDoesNotLeave(t *testing.T) {
	for name, tc := range map[string]struct {
		end  time.Time
		want string
	}{
		"later":         {day(2027, 6, 1), "Boat would be reached in March 2027. After bills, spending, and debt payments, future months come up $100 short, pushing it to June 2027."},
		"never":         {time.Time{}, "Boat would be reached in March 2027. After bills, spending, and debt payments, future months come up $100 short, so it is not reached as things go."},
		"just the same": {day(2027, 3, 1), "Boat is still reached in March 2027, even though future months come up $100 short after bills, spending, and debt payments."},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, "/goals?try=boat&with=30000", func(f *fake) { f.API = share{f.API, tc.end} })
			s.sees("With $300 a month, " + tc.want)
		})
	}
}

func TestAnotherGoalCanBeTried(t *testing.T) {
	s := open(t, "/goals")
	s.sees("New laptop is reached in")
	s.press(`[data-way="japan"] button`)
	s.sees("Japan trip is reached in")
	s.press(`[data-way="insurance"] button`)
	s.sees("The bill behind Car insurance says what it gets each month.")
	s.Press("button", "Open goal")
	s.drawerSays("This saves for Car insurance.")
	s = open(t, "/goals")
	s.press(`[data-way="bike"] button`) // paused: nothing to try
	s.drawerSays("It is paused until Apr 1, 2027.")
}
