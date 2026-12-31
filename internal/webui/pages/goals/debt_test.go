// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package goals_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

var carLoan = goals.Debt{AccountID: "car", Name: "Car Loan", Owed: usd(26_220_00)}

// asksAbout makes a goal look like the car loan.
func asksAbout(id string) func(*fake) {
	return func(f *fake) {
		f.edit = func(p *goals.Page) {
			for _, group := range p.Groups {
				for i := range group.Rows {
					if group.Rows[i].ID == id {
						group.Rows[i].Asks = &carLoan
					}
				}
			}
		}
		f.editGoal = func(g *goals.Goal) {
			if g.ID == id {
				g.Asks = &carLoan
			}
		}
	}
}

// pays makes the Japan trip a goal that pays off the car loan.
func pays(f *fake) {
	f.editGoal = func(g *goals.Goal) {
		g.Pays, g.Form.Growth = &carLoan, pointer(400)
		g.Entries = []goals.Entry{
			{ID: "3", Kind: goals.EntryOwed, Day: day(2026, 12, 2), Account: "Car Loan", Amount: usd(-80_00), Payee: "Interest"},
			{ID: "2", Kind: goals.EntryPaid, Day: day(2026, 12, 1), Account: "Car Loan", Amount: usd(620_00)},
			{ID: "1", Kind: goals.EntryBefore, Day: day(2026, 8, 3), Account: "Car Loan", Amount: usd(2_660_00)},
		}
	}
}

func TestTheQuestionOnThePage(t *testing.T) {
	const question = "Is this goal there to pay off Car Loan?"
	for button, message := range map[string]string{
		"Yes, Japan trip pays off Car Loan":        "Japan trip grows now when you pay Car Loan. $20 is free again.",
		"No, Japan trip does not pay off Car Loan": "Japan trip has nothing to do with Car Loan",
	} {
		s := open(t, "/goals", asksAbout("japan"))
		s.sees(question)
		s.Press("button", button)
		s.saves("debt japan", message)
		if got := given[[]any](t, s.api); !reflect.DeepEqual(got, []any{"car", strings.HasPrefix(button, "Yes")}) {
			t.Errorf("%s answered %v", button, got)
		}
	}
	s := open(t, "/goals", asksAbout("japan"), func(f *fake) {
		ask := f.edit
		f.edit = func(p *goals.Page) { ask(p); p.CanEdit = false }
	})
	s.sees("Japan trip")
	s.lacks(question)
	s = open(t, "/goals")
	s.sees("Japan trip")
	s.lacks("Is this goal there")
}

func TestTheQuestionInTheDrawer(t *testing.T) {
	s := open(t, "/goals?open=japan", asksAbout("japan"))
	s.drawerSays("One question", "Is this goal there to pay off Car Loan?", "the money set aside for it is free again", "Set aside so far")
	s.api.refuseNext(&kernel.InvalidError{Problems: []kernel.Problem{{Field: "account", Code: goals.ProblemDebtTaken, Args: []any{"Car Loan", "Pay off the car"}}}})
	s.inDrawer("Yes")
	s.sees("The goal “Pay off the car” pays off “Car Loan” already.")
	s.drawerSays("Is this goal there to pay off Car Loan?")

	s = open(t, "/goals?open=japan", asksAbout("japan"), func(f *fake) {
		ask := f.editGoal
		f.editGoal = func(g *goals.Goal) { ask(g); g.CanEdit = false }
	})
	s.drawerSays("Japan trip has $3,200 of $5,000.")
	if strings.Contains(s.drawer(), "Is this goal there") {
		t.Error("somebody who may only look is asked")
	}
}

func TestAGoalThatPaysOffADebt(t *testing.T) {
	s := open(t, "/goals?open=japan", pays)
	s.drawerSays("$3,200 of $5,000 is paid off.", "Record a payment", "The debt", "$26,220 owed", "Nothing is set aside for it.", "Paid off so far", "What was paid")
	const log = `[role="dialog"] summary`
	s.User.Click(s.QueryAll(log)[0])
	s.drawerSays("Paid before the goal began", "Added to the debt", "Dec 2, Interest")
	for _, wrong := range []string{"Where it is", "Say where it is", "Set aside so far", "What was set aside", "growth", "Take back"} {
		if strings.Contains(s.drawer(), wrong) {
			t.Errorf("the drawer says %q about a debt", wrong)
		}
	}
	if links := s.QueryAll(`[role="dialog"] a[href="/accounts?open=transfer&to=car"]`); len(links) != 1 {
		t.Errorf("%d ways to a payment", len(links))
	}
	s.inDrawer("More")
	s.lacks("Take out")
	for _, address := range []string{"/goals?aside=japan", "/goals?take=japan", "/goals?locate=japan"} {
		open(t, address, pays).drawerSays("$3,200 of $5,000 is paid off.")
	}
}

func TestAChosenGoalOfADebt(t *testing.T) {
	s := open(t, "/goals?try=japan", func(f *fake) {
		f.edit = func(p *goals.Page) {
			for _, group := range p.Groups {
				for i := range group.Rows {
					if group.Rows[i].ID == "japan" {
						group.Rows[i].Pays = &carLoan
					}
				}
			}
		}
	})
	const under = `[data-way="japan"] `
	s.WaitFor("the way to a payment", func() bool { return len(s.QueryAll(under+`a[href="/accounts?open=transfer&to=car"]`)) == 1 })
	for _, button := range s.QueryAll(under + "button") {
		if strings.TrimSpace(button.Text()) == "Set aside" {
			t.Error("money can be set aside for a goal that pays off a debt")
		}
	}
}

func TestWhatBillsBringToADebt(t *testing.T) {
	const already = "Each month, $620 goes to Car Loan already."
	s := open(t, "/goals?open=japan", pays, func(f *fake) {
		loan := f.editGoal
		f.editGoal = func(g *goals.Goal) {
			loan(g)
			g.Bills = pointer(usd(620_00))
			g.Concern = &goals.Concern{Kind: goals.ConcernBehind, GoalID: "japan", Goal: "Japan trip", Amount: usd(19_05), Free: usd(0)}
		}
	})
	s.drawerSays(already, "Japan trip needs another $19.05 a month. After usual bills, spending, and debt payments, a typical future month only leaves $0.")
	open(t, "/goals?open=japan", pays, func(f *fake) {
		loan := f.editGoal
		f.editGoal = func(g *goals.Goal) {
			loan(g)
			g.Concern = &goals.Concern{Kind: goals.ConcernBehind, GoalID: "japan", Goal: "Japan trip", Amount: usd(19_05), Free: usd(0)}
		}
	}).drawerSays("Japan trip needs $19.05 a month. After usual bills, spending, and debt payments, a typical future month only leaves $0.")

	s = open(t, "/goals?try=japan", func(f *fake) {
		f.edit = func(p *goals.Page) {
			for _, group := range p.Groups {
				for i := range group.Rows {
					if group.Rows[i].ID == "japan" {
						group.Rows[i].Pays, group.Rows[i].Bills = &carLoan, pointer(usd(620_00))
					}
				}
			}
		}
	})
	s.WaitFor("what the bills bring", func() bool {
		under := s.QueryAll(`[data-way="japan"]`)
		return len(under) == 1 && strings.Contains(under[0].Text(), already)
	})
}

// Nobody said what the goal gets or by when, and a bill of $480 pays the $4,000 off in nine payments (#780).
func TestAGoalThatOnlyBillsPay(t *testing.T) {
	const (
		noPlan = "Say what it gets each month to see when it is reached."
		never  = "No monthly amount set"
		bills  = "Bills pay $480 a month towards Car Loan, so it is reached in September 2027."
	)
	first := day(2027, 1, 1)
	last := first.AddDate(0, 9-1, 0)
	for name, c := range map[string]struct {
		change      func(*goals.Row)
		says, lacks []string
		end         string
	}{
		"a bill": {func(*goals.Row) {}, []string{"$0 of $4,000 is paid off.", bills}, []string{noPlan, "already"}, "Sep 2027"},
		"paused": {func(r *goals.Row) {
			r.Standing, r.Reading = goals.Paused, goals.Reading{Kind: goals.ReadsUntil, Day: day(2027, 5, 1)}
		},
			[]string{"It is paused until", bills}, []string{noPlan}, "Sep 2027"},
		"no bill": {func(r *goals.Row) { r.Bills, r.Finish = nil, time.Time{} }, []string{noPlan}, []string{"Bills pay"}, never},
	} {
		t.Run(name, func(t *testing.T) {
			owes := func(r *goals.Row) {
				r.Pays, r.Bills, r.Monthly, r.Later, r.Used, r.Flat = &carLoan, pointer(usd(480_00)), nil, nil, nil, nil
				r.Have, r.Target, r.Percent = pointer(usd(0)), pointer(usd(4_000_00)), 0
				r.Day, r.Standing, r.Finish = time.Time{}, goals.NoDay, last
				r.Reading = goals.Reading{Kind: goals.ReadsToGo, Amount: usd(4_000_00)}
				c.change(r)
			}
			s := open(t, "/goals?open=japan", func(f *fake) {
				f.edit = func(p *goals.Page) {
					for _, group := range p.Groups {
						for i := range group.Rows {
							if group.Rows[i].ID == "japan" {
								owes(&group.Rows[i])
							}
						}
					}
				}
				f.editGoal = func(g *goals.Goal) {
					owes(&g.Row)
					g.Left, g.PausedUntil, g.Concern = g.Target, day(2027, 5, 1), nil // only a paused goal tells the day
				}
			})
			s.drawerSays(c.says...)
			for _, wrong := range c.lacks {
				if strings.Contains(s.drawer(), wrong) {
					t.Errorf("the drawer says %q", wrong)
				}
			}
			way := s.QueryAll(`[data-way="japan"]`)
			if len(way) != 1 || !strings.Contains(way[0].Text(), c.end) || c.end != never && strings.Contains(way[0].Text(), never) {
				t.Errorf("its way does not end with %q", c.end)
			}
		})
	}
}

// Interest and payments of the pause change what a debt needs afterwards, so the amount is said to be for what is owed today.
func TestAPausedGoalForADebtSaysWhatItsAmountIsFor(t *testing.T) {
	for pays, says := range map[bool]string{
		true:  "With what is owed today, it needs $500 a month after that.",
		false: "After that it needs $500 a month.",
	} {
		s := open(t, "/goals?open=japan", func(f *fake) {
			f.editGoal = func(g *goals.Goal) {
				if g.Pays = nil; pays {
					g.Pays = &carLoan
				}
				g.Standing, g.PausedUntil, g.Monthly, g.Later, g.Used, g.Concern = goals.Paused, day(2027, 5, 1), pointer(usd(500_00)), nil, nil, nil
			}
		})
		s.drawerSays("It is paused until", says)
	}
}

func TestDebtsInTheMonth(t *testing.T) {
	of := func(pays, asks string) func(*fake) {
		return func(f *fake) {
			f.propose = func(p *goals.Proposal) {
				for i := range p.Rows {
					switch p.Rows[i].GoalID {
					case pays:
						p.Rows[i].Pays, p.Rows[i].Amount, p.Rows[i].Account = &carLoan, nil, ""
					case asks:
						p.Rows[i].Asks, p.Rows[i].Amount, p.Rows[i].Account = &carLoan, nil, ""
					}
				}
			}
		}
	}
	s := open(t, "/goals?open=aside", of("japan", "laptop"))
	s.drawerSays("Japan trip grows when you pay Car Loan, so nothing is set aside for it.", "New laptop gets nothing yet. Say on the goal whether it is there to pay off Car Loan.")
	for _, label := range s.QueryAll(`[role="dialog"] label`) {
		if text := label.Text(); strings.Contains(text, "Japan trip") && !strings.Contains(text, "round-ups") || strings.Contains(text, "New laptop") {
			t.Errorf("an amount can be typed for %q", text)
		}
	}
	s.pressSubmit()
	s.WaitFor("the plan", s.api.called("all"))
	s.api.mu.Lock()
	for _, ask := range s.api.asked {
		if _, there := ask.Amounts["japan"]; there {
			t.Error("the kernel was given an amount for a goal that pays off a debt")
		}
	}
	s.api.mu.Unlock()

	s = open(t, "/goals?open=aside", func(f *fake) {
		f.propose = func(p *goals.Proposal) {
			p.Rows = []goals.Proposed{{GoalID: "japan", Goal: "Japan trip", Currency: "USD", Pays: &carLoan}}
			p.RoundUp = nil
		}
	})
	s.drawerSays("Nothing to set aside this month", "Japan trip grows when you pay Car Loan")
	if len(s.QueryAll(`[role="dialog"] form`)) > 0 {
		t.Error("there is a form without a field")
	}
}

func TestTheMonthSaysWhatDebtsTake(t *testing.T) {
	s := open(t, "/goals?open=aside", func(f *fake) {
		f.propose = func(p *goals.Proposal) { p.Case, p.Debts = goals.ProposalNothing, total(708_65) }
	})
	s.drawerSays("There is nothing more to set aside this month.", "Paying off debts takes $708.65 this month.")
	if strings.Contains(s.drawer(), "have what they need") {
		t.Error("goals with an open debt are said to have what they need")
	}
}

func TestADebtInTheForm(t *testing.T) {
	s := open(t, "/goals?edit=japan", func(f *fake) {
		f.choose = func(c *goals.Choices) { c.Debts = []goals.Choice{{ID: "car", Name: "Car Loan"}} }
	})
	s.Field("Where the money goes").Change("car")
	s.pressSubmit()
	s.WaitFor("the command", s.api.called("edit japan"))
	if got := given[goals.Edit](t, s.api); got.AccountID != "car" {
		t.Errorf("saved %+v", got)
	}
}

// Report Part A L2: a debt goal paid by bills asks for "Extra a month" on top of those bills,
// passes Extra to Outcome, and saves the combined total.
func TestDebtGoalDrawerAsksForExtraAboveBills(t *testing.T) {
	s := open(t, "/goals?open=japan", pays, func(f *fake) {
		loan := f.editGoal
		f.editGoal = func(g *goals.Goal) {
			loan(g)
			g.Bills = pointer(usd(620_00))
		}
		f.outcome = func(o *goals.Outcome) {
			o.Kind, o.Months, o.Finish, o.Total = goals.Sooner, 10, day(2030, 4, 1), pointer(usd(727_33))
		}
	})
	s.drawerSays("Extra a month", "On top of the $620 paid by bills each month.")
	s.enter("Extra a month", "107.33")
	s.drawerSays("Reached in April 2030, 10 months sooner.")
	s.inDrawer("Use this amount")
	s.WaitFor("plan saved", s.api.called("plan japan"))
	if got := given[*money.Money](t, s.api); got == nil || *got != usd(727_33) {
		t.Errorf("SetPlan got %v, want $727.33", got)
	}
}
