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
	s.WaitFor("the debts known to be expensive", has(s, "4 debts"))
	s.WaitFor("the one nobody can judge", has(s, "1 without an interest rate"))
	s.WaitFor("the cheap ones", has(s, "2 debts"))
}

func TestAnswerQuestions(t *testing.T) {
	app, api := sample(t)
	s := show(t, app, api, "/plan")
	s.WaitFor("the lead", has(s, "Answer 2 questions to see what comes next."))
	for _, text := range []string{"Question 1 of 2", "Question 2 of 2", "Later"} {
		s.WaitFor(text, has(s, text))
	}
	if got := strings.Count(s.Text(), "Question"); got != 3 { // the one in hand, and both in the list
		t.Errorf("%d places say Question: %s", got, s.Text())
	}
	if strings.Count(s.Text(), "steps is done") != 1 {
		t.Error("the page does not say once how many steps are done")
	}
	s.Press("button", "Yes")
	s.WaitFor("the next question", has(s, "Do you get all the money your employer adds to your retirement savings?"))
	s.WaitFor("the focus on it", func() bool { return s.FocusedID() == "step" })
	s.Press("button", "Not sure")
	s.WaitFor("where to look", has(s, "Ask whoever does your pay"))
	link(t, s, "Add a to-do", "/todo?open=new&title=Ask+what+my+employer+adds+for+retirement")
	s.Press("button", "Does not apply")
	s.WaitFor("the first debt", has(s, "Pay off Rewards Credit Card first."))
	s.WaitFor("why one debt is unsure", has(s, "nobody can say whether a debt is expensive"))
	if strings.Contains(s.Text(), "Question") {
		t.Error("a step that comes later is called a question")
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
	s.WaitFor("the other plan", has(s, "2. Pay off every debt but the house"))
}
