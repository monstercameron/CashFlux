// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package goals_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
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
	s.drawerSays(already, "Japan trip needs another $19.05 a month, and a usual month leaves $0 for it.")
	open(t, "/goals?open=japan", pays, func(f *fake) {
		loan := f.editGoal
		f.editGoal = func(g *goals.Goal) {
			loan(g)
			g.Concern = &goals.Concern{Kind: goals.ConcernBehind, GoalID: "japan", Goal: "Japan trip", Amount: usd(19_05), Free: usd(0)}
		}
	}).drawerSays("Japan trip needs $19.05 a month, and a usual month leaves $0 for it.")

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
