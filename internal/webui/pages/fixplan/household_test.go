// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package fixplan_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/store"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/fixplan"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// sample is the example household of the app in the kernel.
func sample(t *testing.T) (*webuitest.App, fixplan.API) {
	t.Helper()
	app := webuitest.New(t)
	data := store.SampleDatasetAt(app.Kernel.Today())
	if _, err := app.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: data.Settings.FXRates})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, app.Fixture, kernel.Members, data.Members...)
	kerneltest.Seed(t, app.Fixture, kernel.Categories, data.Categories...)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, data.Accounts...)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, data.Transactions...)
	return app, fixplan.New(app.Kernel)
}

func show(t *testing.T, app *webuitest.App, api fixplan.API, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/plan", address, page.Page(api), page.Copy)
}

// here is the name of the present step on the path.
func here(s *webuitest.Screen) string {
	for _, stop := range s.QueryAll(`[data-here="true"]`) {
		return stop.Text()
	}
	return ""
}

// along walks the path from its start with the keyboard and returns what it reads out.
func along(s *webuitest.Screen) string {
	s.WaitFor("the path", func() bool { return len(s.QueryAll(`[data-path] [role="slider"]`)) > 0 })
	path := s.QueryAll(`[data-path] [role="slider"]`)[0]
	var said []string
	path.KeyDown("Home")
	for range s.QueryAll("[data-path] li") {
		s.Flush()
		text, _ := path.Attr("aria-valuetext")
		said = append(said, text)
		path.KeyDown("ArrowRight")
	}
	path.KeyDown("Escape")
	s.Flush()
	return strings.Join(said, "\n")
}

// The seven debts of the example, judged by hand from their yearly rates: 24.99%, 19.9%, 7.4% and
// 6.9% are 6% or more, 5.5% and the 4.1% of the mortgage are less, and the loan of the parents
// has no rate.
func TestJudgeTheDebtsOfTheExample(t *testing.T) {
	app, api := sample(t)
	answer, err := api.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[fixplan.StepKind]map[string]bool{ // name to whether it has a rate
		fixplan.ExpensiveDebt: {"Rewards Credit Card": true, "Travel Card (EUR)": true, "Marcus's Car Loan": true, "Priya's Car Loan": true, "Loan from Priya's parents": false},
		fixplan.CheapDebt:     {"Priya's Student Loan": true, "Mortgage": true},
	} {
		at := slices.IndexFunc(answer.Steps, func(s fixplan.Step) bool { return s.Kind == kind })
		for _, debt := range answer.Steps[at].Debts {
			t.Logf("%s: %s owes %v", kind, debt.Name, debt.Owed)
			if rated, listed := want[debt.Name]; !listed || rated != (debt.Rate != nil) {
				t.Errorf("%s is listed in %s", debt.Name, kind)
			}
			delete(want, debt.Name)
		}
		if len(want) > 0 {
			t.Errorf("%s lacks %v", kind, want)
		}
	}
	s := show(t, app, api, "/plan")
	said := along(s)
	for _, want := range []string{"Step 3 of 9: Pay off expensive debt, Open. 4 debts. 1 without an interest rate", "Step 9 of 9: Pay off cheap debt, Open. 2 debts"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not on the path:\n%s", want, said)
		}
	}
	link(t, s, "Loan from Priya's parents has no interest rate", "/accounts?edit=acct-familyloan")
}

func TestAnswerQuestions(t *testing.T) {
	app, api := sample(t)
	s := show(t, app, api, "/plan")
	s.WaitFor("the lead", has(s, "Answer 2 questions to see what comes next."))
	s.WaitFor("the place on the path", func() bool { return here(s) == "Cover your insurance deductibles" })
	if got := strings.Count(s.Text(), "Question"); got != strings.Count(s.Text(), "Question 1 of 2") || got != 2 { // on the path and over the question
		t.Errorf("%d places say Question: %s", got, s.Text())
	}
	if strings.Count(s.Text(), "steps is done") != 1 {
		t.Error("the page does not say once how many steps are done")
	}
	s.Press("button", "Yes")
	s.WaitFor("the next question", has(s, "Do you get all the money your employer adds to your retirement savings?"))
	s.WaitFor("the focus on it", func() bool { return s.FocusedID() == "step" })
	s.WaitFor("the next place on the path", func() bool { return here(s) == "Get all of your employer's money" })
	s.Press("button", "Not sure")
	s.WaitFor("where to look", has(s, "Ask whoever does your pay"))
	link(t, s, "Add a to-do", "/todo?open=new&title=Ask+what+my+employer+adds+for+retirement")
	s.Press("button", "Does not apply")
	s.WaitFor("the first debt", has(s, "Pay off Rewards Credit Card first."))
	s.WaitFor("its place on the path", func() bool { return here(s) == "Pay off expensive debt" })
	s.WaitFor("why one debt is unsure", has(s, "nobody can say whether a debt is expensive"))
	link(t, s, "Add rate for Loan from Priya's parents", "/accounts?edit=acct-familyloan")
	if has(s, "Loan from Priya's parents has no interest rate")() {
		t.Error("the page asks twice for one interest rate")
	}
	if strings.Contains(s.Text(), "Question") {
		t.Error("a step that comes later is called a question")
	}
}

func TestUndoAnAnswerOnTheNextQuestion(t *testing.T) {
	app, api := sample(t)
	s := show(t, app, api, "/plan")
	s.WaitFor("the first question", func() bool { return here(s) == "Cover your insurance deductibles" })
	if has(s, "Answered:")() {
		t.Error("the page speaks of an answer nobody gave")
	}
	s.Press("button", "Yes")
	s.WaitFor("the answer on the next question", has(s, "Answered: Yes."))
	s.WaitFor("the next place on the path", func() bool { return here(s) == "Get all of your employer's money" })
	if n := strings.Count(s.Text(), "Undo"); n != 1 {
		t.Errorf("the page offers Undo %d times", n)
	}
	s.Press("button", "Undo")
	s.WaitFor("the first question again", func() bool { return here(s) == "Cover your insurance deductibles" })
	s.WaitFor("the focus on it", func() bool { return s.FocusedID() == "step" })
	if has(s, "Answered:")() || has(s, "Undo")() {
		t.Errorf("the answer is still there: %s", s.Text())
	}
}

func TestTakeAnAnswerBack(t *testing.T) {
	app, api := sample(t)
	for _, step := range []fixplan.StepKind{fixplan.Deductibles, fixplan.Match} {
		if _, err := api.Answer(t.Context(), step, fixplan.Yes); err != nil {
			t.Fatal(err)
		}
	}
	s := show(t, app, api, "/plan?open=match")
	s.WaitFor("the answer", has(s, "Yes, since"))
	s.Press("button", "Take it back")
	s.WaitFor("the drawer to close", func() bool { return dialogs(s) == 0 })
	s.WaitFor("the question", has(s, "Answer 1 question to see what comes next."))
}

func TestChooseAPlan(t *testing.T) {
	app, api := sample(t)
	s := show(t, app, api, "/plan?open=plan")
	s.WaitFor("the plans", has(s, "All debts first"))
	// The name of a card holds its description too: monstercameron/GoWebFrameWidgets#234.
	s.User.Click(s.QueryAll(`input[value="ramsey"]`)[0])
	s.Press("button", "Use this plan")
	s.WaitFor("the drawer to close", func() bool { return dialogs(s) == 0 })
	s.WaitFor("the other plan", func() bool { return here(s) == "Pay off every debt but the house" })
}
