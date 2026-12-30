// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package goals_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
)

func TestSetAsideThisMonth(t *testing.T) {
	s := open(t, "/goals?open=aside")
	s.drawerSays("Add $6.37 of round-ups to Japan trip", "In Rainy Day Savings")
	s.enter("Japan trip", "111.11")
	s.WaitFor("the kernel to be asked with what was typed", func() bool {
		s.api.mu.Lock()
		defer s.api.mu.Unlock()
		return slices.ContainsFunc(s.api.asked, func(a goals.ProposalAsk) bool { return a.Amounts["japan"] != nil && *a.Amounts["japan"] == usd(111_11) })
	})
	s.pressSubmit()
	s.WaitFor("the plan", s.api.called("all"))
	plan := given[goals.Plan](t, s.api)
	if !slices.Contains(plan.Parts, goals.PlanPart{GoalID: "japan", AccountID: "savings", Amount: usd(111_11)}) || plan.RoundUp == nil {
		t.Errorf("set aside %+v", plan)
	}
	s.closes()
	s.sees(" set aside")
}

func TestSetAsideRefused(t *testing.T) {
	s := open(t, "/goals?open=aside", func(f *fake) {
		f.propose = func(p *goals.Proposal) {
			p.Problems = []kernel.Problem{{Field: "japan", Code: goals.ProblemTooMuch, Args: []any{"Rainy Day Savings", usd(20_00)}}}
		}
	})
	s.enter("Japan trip", "99000")
	s.pressSubmit()
	s.drawerSays("Rainy Day Savings")
	if s.api.called("all")() {
		t.Error("a plan with a problem was carried out")
	}
	if got := s.Field("Japan trip").Value(); got != "99000" {
		t.Errorf("after the refusal the field holds %q", got)
	}
}

func TestSetAsideNothing(t *testing.T) {
	for want, kind := range map[string]goals.ProposalCase{
		"Add a checking or savings account first": goals.ProposalNoAccount,
		"Nothing is free after bills.":            goals.ProposalNoneFree,
		"The last ones get less.":                 goals.ProposalLacking,
		"You can still add more.":                 goals.ProposalNothing,
	} {
		open(t, "/goals?open=aside", func(f *fake) {
			f.propose = func(p *goals.Proposal) { p.Case, p.Lacking = kind, kernel.Total{Amount: usd(80_00)} }
		}).drawerSays(want)
	}
	open(t, "/goals?open=aside", func(f *fake) {
		f.propose = func(p *goals.Proposal) { p.Case, p.Lacking = goals.ProposalLacking, kernel.Total{Amount: usd(0)} }
	}).drawerSays("too little of it is in the accounts where your goals save. Some get less.")
	open(t, "/goals?open=aside", func(f *fake) { f.propose = func(p *goals.Proposal) { p.Rows = nil } }).drawerSays("No goal needs money now")
}

func TestSetAsideForOne(t *testing.T) {
	s := open(t, "/goals?aside=laptop")
	s.drawerSays("$320 to go in all.")
	s.enter("Amount", "50")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("aside laptop"))
	got := given[goals.SetAside](t, s.api)
	if got.AccountID != "checking" || *got.Amount != usd(50_00) || got.FromID != "" || !got.Day.Equal(day(2026, 12, 22)) || got.ID == "" {
		t.Errorf("set aside %+v", got)
	}
	s.drawerSays("New laptop has") // back at the goal
	s.sees("Set aside for New laptop")
}

func TestSetAsideWithTransfer(t *testing.T) {
	s := open(t, "/goals?aside=laptop")
	s.enter("Amount", "50")
	s.Press("switch", "Move it there from another account")
	s.pressSubmit() // without saying from where
	s.drawerSays("From")
	if s.api.called("aside laptop")() {
		t.Fatal("money was set aside although it was not said where it comes from")
	}
	s.Press("radio", "Rainy Day Savings, $8,389.50 free")
	s.drawerSays("Rainy Day Savings: $75,120 becomes $75,070", "Everyday Checking: $4,311.18 becomes $4,361.18")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("aside laptop"))
	if got := given[goals.SetAside](t, s.api); got.FromID != "savings" || got.AccountID != "checking" {
		t.Errorf("set aside %+v", got)
	}
}

func TestSetAsideTooMuch(t *testing.T) {
	s := open(t, "/goals?aside=laptop")
	s.enter("Amount", "99999")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("aside laptop"))
	s.drawerSays("Everyday Checking")
	if got := s.Field("Amount").Value(); got != "99999" {
		t.Errorf("after the refusal the field holds %q", got)
	}
}

func TestTakeOutAndLocate(t *testing.T) {
	s := open(t, "/goals?take=japan&in=savings")
	s.WaitFor("all of it", func() bool { return s.Field("Amount").Value() == "2,000.00" || s.Field("Amount").Value() == "2000.00" })
	s.enter("Amount", "500")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("take japan"))
	if got := given[goals.TakeOut](t, s.api); got.AccountID != "savings" || *got.Amount != usd(500_00) {
		t.Errorf("took out %+v", got)
	}
	s.drawerSays("Japan trip has $2,700 of $5,000.")

	s = open(t, "/goals?locate=japan")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("locate japan"))
	if got := given[goals.Locate](t, s.api); got.AccountID != "savings" || *got.Amount != usd(1_200_00) {
		t.Errorf("located %+v", got)
	}
	s.drawerSays("Japan trip has $3,200 of $5,000.")
}

func TestAdd(t *testing.T) {
	s := open(t, "/goals?open=new&title=Emergency+fund&amount=6000&member=sam")
	s.drawerSays("Three months are $10,200, six are $20,400.")
	s.enter("By when?", "2027-05-31")
	s.drawerSays("That is $1,000 a month.")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("add"))
	got := given[goals.Draft](t, s.api)
	if got.Name != "Emergency fund" || *got.Target != usd(6_000_00) || got.OwnerID != "sam" || got.Idea != goals.IdeaEmergency || !got.Day.Equal(day(2027, 5, 31)) || got.Count != nil {
		t.Errorf("added %+v", got)
	}
	s.sees("Goal added")
	s.drawerSays("Emergency fund has $0 of $6,000.") // the goal opens
}

func TestAddRefused(t *testing.T) {
	s := open(t, "/goals?open=new&amount=6000", func(f *fake) {
		f.refuseNext(&kernel.InvalidError{Problems: []kernel.Problem{{Field: "day", Code: goals.ProblemFuture}}})
	})
	s.names("Boat")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("add"))
	s.WaitFor("the refused field", func() bool {
		invalid, _ := s.Field("By when?").Attr("aria-invalid")
		return invalid == "true"
	})
	if got := s.Field("What is it for?").Value(); got != "Boat" {
		t.Errorf("after the refusal the name is %q", got)
	}
}

func TestAddCheckIns(t *testing.T) {
	s := open(t, "/goals?open=new&title=Walk")
	s.inDrawer("More choices")
	s.Press("radio", "Check-ins")
	s.lacks("How much do you need?")
	s.enter("How many check-ins?", "20")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("add"))
	if got := given[goals.Draft](t, s.api); got.Measure != goals.Checks || *got.Count != 20 || got.Rhythm != goals.Weekly || got.Target != nil {
		t.Errorf("added %+v", got)
	}
}

func TestEdit(t *testing.T) {
	s := open(t, "/goals?edit=japan")
	s.enter("How much do you need?", "5500")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("edit japan"))
	if got := given[goals.Edit](t, s.api); *got.Target != usd(5_500_00) || got.Stamp != "1" || got.Note == "" {
		t.Errorf("saved %+v", got)
	}
	s.drawerSays("Japan trip has $3,200 of $5,500.")
	s.sees("Changes saved")
}

func TestEditConflict(t *testing.T) {
	s := open(t, "/goals?edit=japan", func(f *fake) { f.refuseNext(kernel.ErrConflict) })
	s.enter("How much do you need?", "5500")
	s.api.mu.Lock()
	s.api.editGoal = func(g *goals.Goal) {
		g.Form.Stamp, g.Form.Name, g.Form.Target = "2", "Japan trip", pointer(usd(5_200_00))
	}
	s.api.mu.Unlock()
	s.pressSubmit()
	s.sees("Use mine")
	if got := s.Field("How much do you need?").Value(); got != "5500" {
		t.Errorf("the conflict changed the field to %q", got)
	}
}

func TestPauseAndResume(t *testing.T) {
	s := open(t, "/goals?pause=japan")
	s.enter("Start again on", "2027-04-01")
	s.drawerSays(" instead of ")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("pause japan"))
	s.sees("Japan trip paused until Apr 1, 2027")

	s = open(t, "/goals?open=bike")
	s.more("Resume")
	s.saves("resume bike", "Cargo bike resumed")
}

func TestAnotherAmount(t *testing.T) {
	for want, o := range map[string]goals.Outcome{
		"Reached in April 2027, 1 month sooner.":                                     {Kind: goals.Sooner, Finish: day(2027, 4, 1), Months: 1},
		"Reached in April 2028, 11 months later.":                                    {Kind: goals.Later, Finish: day(2028, 4, 1), Months: 11},
		"Reached in May 2027, as now.":                                               {Kind: goals.Same, Finish: day(2027, 5, 1)},
		"Reached in May 2027.":                                                       {Kind: goals.ReachedIn, Finish: day(2027, 5, 1)},
		"That is not enough to get there.":                                           {Kind: goals.Never},
		"With that, it would be reached in May 2027.":                                {Kind: goals.Same, Finish: day(2027, 5, 1), TooMuch: pointer(usd(40_00))},
		"After bills, spending, and debt payments, future months come up $40 short.": {Kind: goals.Same, Finish: day(2027, 5, 1), TooMuch: pointer(usd(40_00))},
	} {
		open(t, "/goals?open=japan", func(f *fake) { f.outcome = func(out *goals.Outcome) { *out = o } }).drawerSays(want)
	}
	s := open(t, "/goals?open=japan")
	s.enter("Amount a month", "400")
	s.inDrawer("Use this amount")
	s.WaitFor("the command", s.api.called("plan japan"))
	s.sees("Japan trip has a new monthly amount")
}

func TestOneGoal(t *testing.T) {
	for _, tc := range []struct{ address, menu, button, call, message string }{
		{"/goals?open=japan", "Finish goal", "", "finish japan", "Japan trip finished. $2,000 is free again."},
		{"/goals?open=japan", "Delete goal", "", "remove japan", "Japan trip deleted. $2,000 is free again."},
		{"/goals?open=pension", "Delete goal", "", "remove pension", "Ask for my pension statement deleted"},
		{"/goals?open=washer", "", "Open again", "reopen washer", "Washing machine is open again"},
		{"/goals?open=tires", "", "Finish goal", "finish tires", "Winter tires finished. $600 is free again."},
		{"/goals?open=pension", "", "Mark done", "done pension", "Ask for my pension statement is done"},
		{"/goals?open=weekends", "", "Check in", "check weekends", "Checked in"},
	} {
		t.Run(tc.call, func(t *testing.T) {
			s := open(t, tc.address)
			s.drawerSays("More")
			if tc.menu != "" {
				s.more(tc.menu)
			} else {
				s.inDrawer(tc.button)
			}
			s.saves(tc.call, tc.message)
		})
	}
}

func TestMoveDay(t *testing.T) {
	s := open(t, "/goals")
	s.Press("button", "Move to Jan 31, 2027")
	s.saves("day laptop", "New laptop moved to Jan 31, 2027")
}

func TestTakeBack(t *testing.T) {
	s := open(t, "/goals?open=japan")
	const log = `[role="dialog"] summary`
	s.WaitFor("the goal", func() bool { return len(s.QueryAll(log)) > 0 })
	s.User.Click(s.QueryAll(log)[0])
	s.drawerSays("Round-ups", "From before")
	s.inDrawer("Take back")
	s.saves("back j4", "$11.42 taken back")
}

func TestOrder(t *testing.T) {
	s := open(t, "/goals?open=order")
	s.drawerSays("Kitchen renovation")
	s.inDrawer("Down")
	s.drawerSays("Was ")
	s.inDrawer("Save order")
	s.WaitFor("the command", s.api.called("order"))
	if got := given[[]string](t, s.api); got[0] != "kitchen" || got[1] != "laptop" {
		t.Errorf("saved the order %v", got)
	}
	s.closes()
	s.sees("Order saved")
}

func TestRoundUps(t *testing.T) {
	s := open(t, "/goals?open=roundups")
	s.Press("switch", "Round up what we spend")
	s.WaitFor("the command", s.api.called("roundups"))
	if got := given[goals.RoundUpRule](t, s.api); got.On || got.GoalID != "japan" {
		t.Errorf("saved %+v", got)
	}
	s.sees("Round-ups saved")
	s.lacks("From these accounts")
}

func TestRoundUpsRefused(t *testing.T) {
	s := open(t, "/goals?open=roundups", func(f *fake) {
		f.refuseNext(&kernel.InvalidError{Problems: []kernel.Problem{{Field: "on", Code: goals.ProblemRoundUpTwice}}})
	})
	s.Press("switch", "Round up what we spend")
	s.WaitFor("the command", s.api.called("roundups"))
	s.WaitFor("the switch to go back", func() bool {
		on, _ := s.Find("switch", "Round up what we spend").Attr("aria-checked")
		return on == "true"
	})
}
