// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package fixplan_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/fixplan"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func open(t *testing.T, api fixplan.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/plan", address, page.Page(api), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

// changed answers like the example, with its page changed.
type changed struct {
	fixplan.API
	change func(*fixplan.Page)
}

func (c changed) Page(ctx context.Context) (fixplan.Page, error) {
	p, err := c.API.Page(ctx)
	c.change(&p)
	return p, err
}

func with(change func(*fixplan.Page)) fixplan.API { return changed{made(), change} }

// only leaves one step, so that it is the one to do now.
func only(step fixplan.Step) fixplan.API {
	return with(func(p *fixplan.Page) { p.Steps, p.Now, p.Done, p.Questions, p.Old = []fixplan.Step{step}, 0, 0, 1, nil })
}

func link(t *testing.T, s *webuitest.Screen, name, want string) {
	t.Helper()
	if got, _ := s.Find("link", name).Attr("href"); got != want {
		t.Errorf("%s goes to %q, not %q", name, got, want)
	}
}

func dialogs(s *webuitest.Screen) int { return len(s.QueryAll(`[role="dialog"]`)) }

func TestNameTheFirstDebt(t *testing.T) {
	s := open(t, made(), "/plan")
	s.WaitFor("the answer", has(s, "Pay off Visa first. You owe $2,140 on it, at 26.9% a year."))
	s.WaitFor("the present step", has(s, "Step 3 of 9Pay off expensive debtOpen. Now. 6 debts. 1 without an interest rate"))
	s.WaitFor("how far the plan is", has(s, "2 of 9 steps are done"))
	said := along(s)
	for _, want := range []string{"Done. You said so Dec\u00a03", "Cannot be judged yet. Lasts 1.3 months", "Open. 2 debts"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not on the path:\n%s", want, said)
		}
	}
	link(t, s, "Northwind Home and Garden store card was last confirmed Nov 17", "/accounts?confirm=store")
	link(t, s, "Plan the payoff", "/debt")
	if has(s, "Line of credit")() && has(s, "Money from an aunt")() {
		t.Error("all debts are shown at once")
	}
	s.Press("button", "Show 2 more")
	s.WaitFor("the last debt", has(s, "Money from an aunt"))
	link(t, s, "Add rate for Money from an aunt", "/accounts?edit=family")
	if strings.Contains(s.Text(), "web.fixplan") {
		t.Error("a message has no wording")
	}
}

func TestSentences(t *testing.T) {
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	target, short := usd(1_000_00), usd(580_00)
	first := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	debt := []fixplan.Debt{{AccountID: "a", Name: "Everyday Checking", Owed: usd(86_00), Overdrawn: true}}
	lack := func(l fixplan.Lack) fixplan.Step {
		return fixplan.Step{Kind: fixplan.Reserve, Number: 1, State: fixplan.Unknown, Lack: &l}
	}
	for want, api := range map[string]fixplan.API{
		"Bring Everyday Checking back above zero first. It is overdrawn by $86.": only(fixplan.Step{Kind: fixplan.ExpensiveDebt, State: fixplan.ToDo, Debts: debt}),
		"Pay off Loan first. You owe $5 on it.": only(fixplan.Step{Kind: fixplan.AllDebts, State: fixplan.ToDo,
			Debts: []fixplan.Debt{{AccountID: "a", Name: "Loan", Owed: usd(5_00)}}}),
		"Save $580 more first. That gives you $1,000 for surprises.": only(fixplan.Step{Kind: fixplan.Starter, State: fixplan.ToDo,
			Savings: &fixplan.Savings{Cash: kernel.Total{Amount: usd(420_00)}, Target: &target, Short: &short, Percent: 42}}),
		"First find out what your insurance deductibles are.":                               only(fixplan.Step{Kind: fixplan.Deductibles, State: fixplan.FindOut, Answer: fixplan.Unsure}),
		"Get all of your employer's money first. It is part of your pay.":                   only(fixplan.Step{Kind: fixplan.Match, State: fixplan.ToDo, Answer: fixplan.No}),
		"Answer 1 question to see what comes first.":                                        only(fixplan.Step{Kind: fixplan.Match, State: fixplan.Ask}),
		"Add the interest rate of Visa to see what comes next.":                             only(lack(fixplan.Lack{Kind: fixplan.InterestRate, AccountID: "visa", Name: "Visa"})),
		"Add an exchange rate for CHF, EUR to see what comes next.":                         only(lack(fixplan.Lack{Kind: fixplan.ExchangeRate, Currencies: []string{"CHF", "EUR"}})),
		"The next step needs one whole month of your spending. You can see it from Jan 1":   only(lack(fixplan.Lack{Kind: fixplan.Month, From: first})),
		"The balance of Visa cannot be worked out":                                          only(lack(fixplan.Lack{Kind: fixplan.Balance, AccountID: "visa", Name: "Visa"})),
		"Add what you spend to see what comes next.":                                        only(lack(fixplan.Lack{Kind: fixplan.Spending})),
		"What is left has no end: keep investing, and give.":                                with(func(p *fixplan.Page) { p.Steps[p.Now] = fixplan.Step{Kind: fixplan.Give, State: fixplan.NoEnd} }),
		"All 9 steps are done. Look again when your pay, your debts or your family change.": with(func(p *fixplan.Page) { p.Now = len(p.Steps) }),
		"Answer 2 questions to see what comes next.":                                        with(func(p *fixplan.Page) { p.Now, p.Questions = 4, 2 }),
		"The next step depends on 2 questions nobody has answered yet.":                     with(func(p *fixplan.Page) { p.Now, p.Questions, p.CanEdit = 4, 2, false }),
	} {
		t.Run(want, func(t *testing.T) {
			s := open(t, api, "/plan")
			s.WaitFor(want, has(s, want))
			if strings.Contains(s.Text(), "web.fixplan") {
				t.Errorf("a message has no wording: %s", s.Text())
			}
		})
	}
}

func TestSaveWithAGoal(t *testing.T) {
	s := open(t, with(func(p *fixplan.Page) { p.Steps[3].State, p.Steps[3].Lack = fixplan.ToDo, nil }), "/plan?open=reserve")
	s.WaitFor("where it stands", has(s, "$5,100 more makes it last 3 months."))
	s.WaitFor("why", has(s, "Why this step"))
	link(t, s, "Save with a goal", "/goals?amount=5100.00&open=new&title=Emergency+fund")
	link(t, s, "Move money", "/accounts?open=transfer")
}

func TestSetAsideForTheGoalThereIs(t *testing.T) {
	s := open(t, with(func(p *fixplan.Page) {
		p.Steps[3].State, p.Steps[3].Lack, p.Steps[3].Savings.GoalID = fixplan.ToDo, nil, "rainy"
	}), "/plan?open=reserve")
	link(t, s, "Set aside", "/goals?aside=rainy")
}

func TestEveryStepOpens(t *testing.T) {
	for plan, words := range map[fixplan.PlanKind][]string{
		fixplan.OrderOfOperations: {"deductibles", "match", "debt", "reserve", "roth", "limits", "quarter", "ahead", "cheap"},
		fixplan.BabySteps:         {"starter", "debts", "reserve", "fifteen", "college", "home", "give"},
	} {
		api := made()
		if _, err := api.Choose(t.Context(), plan); err != nil {
			t.Fatal(err)
		}
		for _, word := range words {
			s := open(t, api, "/plan?open="+word)
			s.WaitFor(word, func() bool { return dialogs(s) == 1 && has(s, "Why this step")() })
			if strings.Contains(s.Text(), "web.fixplan") {
				t.Errorf("%s: a message has no wording: %s", word, s.Text())
			}
		}
	}
}

func TestViewersOnlyLook(t *testing.T) {
	viewer := with(func(p *fixplan.Page) { p.CanEdit = false })
	s := open(t, viewer, "/plan")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	link(t, s, "Plan the payoff", "/debt")
	for _, offered := range s.QueryAll("a") {
		if name := offered.Text(); name == "Pay" || name == "Add rate" {
			t.Errorf("a viewer is offered %q", name)
		}
	}
	s = open(t, viewer, "/plan?open=match")
	s.WaitFor("the answer", has(s, "Yes, since Dec 3"))
	if has(s, "Take it back")() {
		t.Error("a viewer can take an answer back")
	}
	s = open(t, viewer, "/plan?open=plan")
	s.WaitFor("the plans", has(s, "All debts first"))
	if has(s, "Use this plan")() {
		t.Error("a viewer can change the plan")
	}
}

func TestNothingYet(t *testing.T) {
	s := open(t, with(func(p *fixplan.Page) { *p = fixplan.Page{Today: p.Today, CanEdit: true, Empty: true} }), "/plan")
	s.WaitFor("the empty page", has(s, "Find out what to do first"))
	link(t, s, "Add account", "/accounts?open=new")
}

func TestUnknownStep(t *testing.T) {
	s := open(t, made(), "/plan?open=starter") // a step of the other plan
	s.WaitFor("the explanation", has(s, "This no longer exists"))
	s.Press("button", "Close")
	s.WaitFor("the drawer to close", func() bool { return dialogs(s) == 0 })
}

// refusing cannot save anything.
type refusing struct{ fixplan.API }

func (refusing) Answer(context.Context, fixplan.StepKind, fixplan.Answer) (kernel.Receipt, error) {
	return kernel.Receipt{}, errors.Join(kernel.ErrForbidden)
}

func TestRefusedAnswer(t *testing.T) {
	s := open(t, refusing{made()}, "/plan?open=match")
	s.Press("button", "No")
	s.WaitFor("the reason", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
	if dialogs(s) != 1 {
		t.Error("the drawer closed although nothing was saved")
	}
}

func TestHaveShowsMissingAndWhereShowsOverdrawn(t *testing.T) {
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	target, short := usd(1000_00), usd(600_00)
	s := open(t, with(func(p *fixplan.Page) {
		p.Steps[3] = fixplan.Step{
			Kind: fixplan.Reserve, Number: 4, State: fixplan.ToDo,
			Savings: &fixplan.Savings{
				Cash:    kernel.Total{Amount: usd(400_00), Missing: []string{"EUR"}},
				Target:  &target,
				Short:   &short,
				Percent: 40,
			},
		}
	}), "/plan?open=reserve")
	s.WaitFor("missing currency in have()", has(s, "$400 of $1,000 (without EUR)"))
	s = open(t, only(fixplan.Step{
		Kind: fixplan.ExpensiveDebt, State: fixplan.ToDo,
		Debts: []fixplan.Debt{{AccountID: "chk", Name: "Checking", Owed: usd(86_00), Overdrawn: true}},
	}), "/plan?open=debt")
	s.WaitFor("overdrawn wording in drawer", has(s, "Bring Checking back above zero first. It is overdrawn by $86."))
}

func TestUnknownOpenDrawerTitle(t *testing.T) {
	s := open(t, made(), "/plan?open=unknown")
	s.WaitFor("gone body", has(s, "This no longer exists"))
	if dlg := s.QueryAll(`[role="dialog"]`); len(dlg) == 1 && strings.Contains(dlg[0].Text(), "Plans") {
		t.Errorf("unknown drawer should not use Plans title: %s", dlg[0].Text())
	}
}

func TestCashMissingCurrenciesShown(t *testing.T) {
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	cash := kernel.Total{Amount: usd(42735_54), Missing: []string{"CHF"}}

	// 1. Deductibles step on /plan and /plan?open=deductibles.
	s := open(t, with(func(p *fixplan.Page) {
		p.Now = 0
		p.Steps[0].Savings = &fixplan.Savings{Cash: cash}
	}), "/plan")
	s.WaitFor("deductibles cash names CHF", has(s, "$42,735.54 in cash and savings (without CHF)"))

	s = open(t, with(func(p *fixplan.Page) {
		p.Steps[0].Savings = &fixplan.Savings{Cash: cash}
	}), "/plan?open=deductibles")
	s.WaitFor("deductibles drawer names CHF", has(s, "$42,735.54 in cash and savings (without CHF)"))

	// 2. where() case with Short != nil && Target != nil, plus path Lasts note.
	target, short := usd(50000_00), usd(7264_46)
	s = open(t, with(func(p *fixplan.Page) {
		p.Now = 3
		p.Steps[3] = fixplan.Step{
			Kind: fixplan.Reserve, Number: 4, State: fixplan.ToDo,
			Savings: &fixplan.Savings{Cash: cash, Target: &target, Short: &short, Percent: 85, Tenths: 25},
		}
	}), "/plan?open=reserve")
	s.WaitFor("where short case names CHF", has(s, "You have $42,735.54 in cash and savings (without CHF)."))
	s.WaitFor("path lasts note names CHF", has(s, "Lasts 2.5 months (without CHF)"))

	// 3. where() case with Short == nil (enough cash already, CHF still unpriced).
	doneTarget := usd(15000_00)
	s = open(t, with(func(p *fixplan.Page) {
		p.Steps[3] = fixplan.Step{
			Kind: fixplan.Reserve, Number: 4, State: fixplan.Done,
			Savings: &fixplan.Savings{Cash: cash, Month: usd(5000_00), Target: &doneTarget, Percent: 100, Tenths: 85},
		}
	}), "/plan?open=reserve")
	s.WaitFor("where enough case names CHF", has(s, "You have $42,735.54 in cash and savings (without CHF)."))
}
