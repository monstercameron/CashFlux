// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// The names of the records of anyone, so that a person can ask for them.
var (
	assistantAccountNames  = []string{"Maple", "Birch", "Cedar", "Aspen", "Willow"}
	assistantCategoryNames = []string{"Apples", "Pears", "Plums", "Cherries"}
	assistantBudgetNames   = []string{"Orchard", "Meadow", "Garden", "Forest"}
	assistantGoalNames     = []string{"Paris", "Rome", "Oslo", "Lima"}
)

// name gives the records of anyone other names.
func (a *anyone) name() {
	a.t.Helper()
	if _, err := a.Do(a.t.Context(), kernel.Command{Name: "test.name", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for i := range assistantAccountNames {
			account, err := kernel.Require(tx, kernel.Accounts, fmt.Sprint("a", i))
			if account.Name = assistantAccountNames[i]; err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Accounts, account); err != nil {
				return err
			}
		}
		for i := range assistantCategoryNames {
			category, err := kernel.Require(tx, kernel.Categories, fmt.Sprint("c", i))
			if category.Name = assistantCategoryNames[i]; err != nil {
				return err
			}
			budget, err := kernel.Require(tx, kernel.Budgets, fmt.Sprint("b", i))
			if budget.Name = assistantBudgetNames[i]; err != nil {
				return err
			}
			goal, err := kernel.Require(tx, kernel.Goals, fmt.Sprint("g", i))
			if goal.Name = assistantGoalNames[i]; err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Categories, category); err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Budgets, budget); err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Goals, goal); err != nil {
				return err
			}
		}
		return nil
	}}); err != nil {
		a.t.Fatal(err)
	}
}

// questioned is a household with its assistant.
type questioned struct {
	*anyone
	api assistant.API
}

// asked is what the assistant says to a question.
func (q questioned) asked(question string) []assistant.Fact {
	q.t.Helper()
	says, err := q.api.Answer(q.t.Context(), question)
	if err != nil || len(says) == 0 {
		q.t.Fatalf("%s, %q: %+v, %v", q.about, question, says, err)
	}
	return says
}

// belowZero are the sentences that name an amount below zero without its sign.
var belowZero = []assistant.FactKind{assistant.SayOwed, assistant.SayDebt, assistant.SayOverdrawn, assistant.SayBudgetOver, assistant.SayShort}

// says checks that a question is answered with a total, or that nobody knows it when all of it is without a
// rate. What is missing has to be named with it.
func (q questioned) says(what, question string, want kernel.Total) {
	q.t.Helper()
	facts := q.asked(question)
	var got kernel.Total
	switch first := facts[0]; {
	case first.Kind == assistant.SayUnknown:
		got = kernel.Total{Amount: money.Zero(want.Amount.Currency), Missing: first.Currencies}
	case first.Kind == assistant.SaySpentNothing:
		got.Amount = money.Zero(want.Amount.Currency)
	case first.Kind == assistant.CannotSay:
		q.t.Errorf("%s: %q gets no answer", q.about, question)
		return
	case slices.Contains(belowZero, first.Kind):
		got.Amount = first.Amount.Neg()
	default:
		got.Amount = first.Amount
	}
	for _, fact := range facts {
		if fact.Kind == assistant.SayMissing {
			got.Missing = fact.Currencies
		}
	}
	q.seen[what]++
	if got.Amount != want.Amount || !slices.Equal(got.Missing, want.Missing) {
		q.t.Errorf("%s, %s: the assistant says %+v and the page %+v", q.about, what, facts, want)
	}
}

// TestTheAssistantSaysWhatThePagesSay asks for the figures of many households, with accounts in currencies
// that have an exchange rate and in one that has none, and opens the pages they are from. Afterwards the
// household is as it was: a question changes nothing, whatever it is, and one in a conversation keeps only
// the conversation (#394).
func TestTheAssistantSaysWhatThePagesSay(t *testing.T) {
	t.Parallel()
	seen := map[string]int{}
	for seed := range uint64(40) {
		a := &anyone{t: t, state: seed + 101, seen: seen, about: fmt.Sprintf("seed %d", seed), Fixture: kerneltest.New(t, func(c *kernel.Config) {
			c.Reactions, c.Invariants = reactions(), invariants()
		})}
		a.write()
		a.name()
		q := questioned{a, assistant.NewWith(a.Kernel, assistantOutside(a.Kernel, nil))}
		before := a.Store.Dump()
		q.worth()
		q.spent()
		q.month()
		q.lists()
		for _, question := range []string{"can we afford $300", "can we afford a $2,500 sofa by June", "what if we moved to the moon", "is anything unusual",
			"how is our financial health", "what bills are due", "show me the last few transactions", "what did we spend the most on"} {
			q.asked(question)
		}
		if !reflect.DeepEqual(before, a.Store.Dump()) {
			t.Fatalf("%s: a question changed something", a.about)
		}
		for i, question := range []string{"can we afford $300", "what is our net worth", "what if we moved to the moon"} {
			id := fmt.Sprint("q", i)
			if _, err := q.api.Ask(t.Context(), assistant.Question{ID: id, AnswerID: id + "-a", ConversationID: "talk", Text: question}); err != nil {
				t.Fatal(err)
			}
		}
		after := a.Store.Dump()
		delete(after, kernel.Conversations.Table())
		if !maps.EqualFunc(before, after, maps.Equal) {
			t.Fatalf("%s: a conversation changed more than itself", a.about)
		}
	}
	for what, times := range seen {
		if times < 20 {
			t.Errorf("%s was compared only %d times: this tests too little", what, times)
		}
	}
	if len(seen) < 9 {
		t.Errorf("only these were compared: %v", seen)
	}
}

func (q questioned) worth() {
	q.t.Helper()
	page, err := networth.New(q.Kernel).Page(q.t.Context(), networth.View{Months: 1})
	read(q.anyone, page, err)
	q.says("net worth", "what is our net worth", page.Net)
	if parts := q.asked("what is our net worth")[1:]; len(parts) > 0 && parts[0].Kind == assistant.SayMadeOf {
		q.same("what is owned and owed", [2]money.Money{parts[0].Amount, parts[0].Than}, [2]money.Money{page.Own.Total.Amount, page.Owe.Total.Amount})
	}
	home, err := dashboard.New(q.Kernel).Page(q.t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileAccounts: {"count": "20"}, dashboard.TileTasks: nil}})
	read(q.anyone, home, err)
	if home.Spendable.State != dashboard.Unknown {
		q.says("cash", "how much cash do we have", home.Spendable.Cash)
	}
	if home.Spendable.State == dashboard.Fine {
		q.says("what can be spent", "what can we spend", home.Spendable.Left)
	}
	for _, row := range home.Tiles.Accounts.Rows {
		q.says("the balance of an account", "what is the balance of "+row.Name, kernel.Total{Amount: row.Balance})
	}
	q.same("open to-dos", q.asked("what are my tasks")[0].Count, home.Tiles.Tasks.Open)
}

// month compares this month with the same days of the last one, as Home, Insights and Reports say it.
func (q questioned) month() {
	q.t.Helper()
	type said struct {
		Way               string
		Spent, Difference money.Money
		Mover, MoverWay   string
	}
	page, err := q.api.Insights(q.t.Context())
	read(q.anyone, page, err)
	insights := said{string(page.Month.Compared), page.Month.Spent.Amount, page.Month.Difference, page.Month.Mover, string(page.Month.MoverCompared)}
	home, err := dashboard.New(q.Kernel).Page(q.t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: nil}})
	read(q.anyone, home, err)
	m := home.Tiles.Month
	onHome := said{string(m.Compared), m.Flow.Spending.Amount, m.Difference, m.Mover, ""}
	if !m.MoverChange.IsZero() {
		onHome.MoverWay = map[bool]string{true: string(assistant.More), false: string(assistant.Less)}[m.MoverUp]
	}
	q.same("this month and the last", insights, onHome)
	if m.Compared == dashboard.NotCompared {
		return
	}
	report, err := reports.New(q.Kernel).Page(q.t.Context(), reports.View{Time: reports.Time{Kind: reports.Month, From: q.march(1, 1)}})
	read(q.anyone, report, err)
	if a := report.Answer; a.Case == reports.Compared && a.Change.By != m.Difference {
		q.t.Errorf("%s: Reports says %+v and Home %+v", q.about, a, m)
	}
	q.seen["the change on Reports"]++
}

func (q questioned) spent() {
	q.t.Helper()
	for when, back := range map[string]int{"this month": 0, "last month": -1} {
		page, err := reports.New(q.Kernel).Page(q.t.Context(), reports.View{Time: reports.Time{Kind: reports.Month, From: q.march(1, 1).AddDate(0, back, 0)}})
		read(q.anyone, page, err)
		if !page.Out.Amount.IsNegative() {
			q.says("spending "+when, "what did we spend "+when, page.Out)
		}
		for _, line := range page.Went.Lines {
			if slices.Contains(assistantCategoryNames, line.Name) && line.Kind == reports.Named && page.Out.Complete() && !line.Amount.IsNegative() {
				q.says("a category "+when, "how much did we spend on "+line.Name+" "+when, kernel.Total{Amount: line.Amount})
			}
		}
	}
}

func (q questioned) lists() {
	q.t.Helper()
	page, err := budgets.New(q.Kernel).Page(q.t.Context(), budgets.View{})
	read(q.anyone, page, err)
	for _, line := range page.Budgets {
		left, err := line.Limit.Sub(line.Spent)
		if facts := q.asked("how is the " + line.Name + " budget"); err == nil && facts[0].Kind != assistant.SayUnknown {
			q.says("what is left of a budget", "how is the "+line.Name+" budget", kernel.Total{Amount: left})
		}
	}
	plans, err := goals.New(q.Kernel).Page(q.t.Context(), goals.View{Finished: true})
	read(q.anyone, plans, err)
	for _, group := range plans.Groups {
		for _, row := range group.Rows {
			q.says("what a goal has", "how is the "+row.Name+" goal", kernel.Total{Amount: *row.Have})
		}
	}
}
