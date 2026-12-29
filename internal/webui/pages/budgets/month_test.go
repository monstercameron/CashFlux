// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestPlanAMonth(t *testing.T) {
	app, api := household(t)
	april := budgets.View{From: date(4, 1), To: date(4, 30)}
	s := open(t, app, api, "/budgets")
	s.Press("button", "More")
	s.Press("menuitem", "Plan April 2026")
	s.WaitFor("the plan", has(s, "This gives out", "$638 in Feb, now $600", "Also give a budget to"))
	s.Find("textbox", "Amount for Food").Input("650")
	s.WaitFor("what it comes to", has(s, "$2,100"))
	inDrawer(s, "Save the plan")
	s.WaitFor("the message", has(s, "April 2026 is planned, 1 budget changed"))
	s.WaitFor("the drawer to close", closed(s))
	if food, now := line(t, api, april, "food").Limit, line(t, api, budgets.View{}, "food").Limit; food != usd(65000) || now != usd(60000) {
		t.Errorf("April has %v and March %v", food, now)
	}
	s.Press("button", "Undo")
	s.WaitFor("the old plan", func() bool { return line(t, api, april, "food").Limit == usd(60000) })
}

func TestPlanFromWhatIsSpent(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=plan&start=usual&month=2026-04")
	s.WaitFor("the plan", has(s, "What you usually spend", "This gives out"))
	enter(s, "Give out at most", "1500")
	s.WaitFor("a plan that fits", has(s, "This gives out $1,500"))
	s.Find("textbox", "Amount for Rent").Input("1400")
	s.Find("textbox", "Amount for Food").Input("200")
	s.WaitFor("why it does not fit", has(s, "The amounts that stay already come to"))
}

func TestFinishAMonth(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	s := open(t, app, api, "/budgets?month=2026-02&open=close")
	s.WaitFor("the month", has(s, "In February 2026 $4,200 came in", "Overspent", "$38 over", "Your budgets have $12 left. The $38 over is already taken off.", "Give it to a goal"))
	if strings.Contains(s.Text(), "Only monthly budgets") {
		t.Error("all budgets are monthly, and the drawer speaks of others")
	}
	inDrawer(s, "Move money")
	s.WaitFor("where it can come from", has(s, "gives $38, $12 left"))
}

// When records begin after the 1st of a closed month, Finish says why what is left is not known
// and offers no goal. Once leftover is moved or skipped, the drawer says so instead of showing a dead selector.
func TestFinishAMonthIncompleteAndMoved(t *testing.T) {
	app := webuitest.New(t)
	f := app.Fixture
	f.Clock.Set(time.Date(2026, time.December, 29, 12, 0, 0, 0, time.UTC))
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(500000)},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "vac", Name: "Vacation", AccountID: "chk", TargetAmount: usd(100000)},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(80000), OwnerID: budgets.Shared, Scope: domain.ScopeShared, EffectiveFrom: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "nov-10", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.November, 10, 0, 0, 0, 0, time.UTC), Amount: usd(-20000)},
	)
	s := open(t, app, api, "/budgets?month=2026-11&open=close")
	s.WaitFor("the drawer", has(s, "Left over"))
	if strings.Contains(s.Text(), "Give it to a goal") {
		t.Errorf("incomplete month still offers a goal: %s", s.Text())
	}
	if !strings.Contains(s.Text(), "Your records for November 2026 begin on Nov 10, so what is left of the month is not known.") {
		t.Errorf("missing incomplete-month explanation: %s", s.Text())
	}
	if !strings.Contains(s.Text(), "Based on the records you have, your budgets have $600 left.") {
		t.Errorf("missing partial-leftover wording: %s", s.Text())
	}

	// Add a transaction on Nov 1 so the month is complete, pick Vacation, and move leftover.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "nov-1", AccountID: "chk", CategoryID: "food", Date: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), Amount: usd(-5000)},
	)
	app.Tell(t.Context(), "transactions.add")
	s.WaitFor("goal selector", has(s, "Give it to a goal"))
	s.Field("Give it to a goal").Change("vac")
	s.WaitFor("move button", has(s, "Move $550 to Vacation"))
	inDrawer(s, "Move $550 to Vacation")
	s.WaitFor("moved confirmation", has(s, "You moved $550 to Vacation."))
	if strings.Contains(s.Text(), "Give it to a goal") {
		t.Errorf("moved month still offers a goal: %s", s.Text())
	}
	if strings.Contains(s.Text(), "Your budgets have $550 left.") {
		t.Errorf("moved month still says left: %s", s.Text())
	}
}

// What envelopes have left stays in them, also when leftovers were once to be added to the income.
func TestFinishAMonthOfEnvelopes(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	if _, err := api.SetPoolLeftover(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets?month=2026-03&open=close")
	s.WaitFor("the income", has(s, "It is added to the income of the next month."))
	if _, err := api.SetMethod(t.Context(), budgets.Envelope); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the envelopes", has(s, "It stays in them for the next month."))
	if strings.Contains(s.Text(), "income of the next month") {
		t.Error("what stays in the envelopes is also added to the income")
	}
	s = open(t, app, api, "/budgets?open=rules")
	s.WaitFor("the rules", has(s, "You budget with Envelope."))
	if strings.Contains(s.Text(), "Add what last month left") {
		t.Error("envelopes offer to add to the income what stays in them")
	}
}

func TestRepeatAnAddition(t *testing.T) {
	app, api := household(t)
	food := line(t, api, february, "food")
	if _, err := api.Raise(t.Context(), budgets.Raise{ID: "food", Stamp: food.Stamp, Day: date(2, 1), Amount: usd(3800)}); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets?month=2026-02&open=close")
	s.WaitFor("the addition", has(s, "One-time additions", "Allow the same again in March 2026?"))
	inDrawer(s, "Repeat 1 addition")
	s.WaitFor("the message", has(s, "Additions repeated"))
	if got := line(t, api, budgets.View{}, "food"); got.Raised != usd(3800) {
		t.Errorf("March has %v more", got.Raised)
	}
	s.WaitFor("nothing to repeat", func() bool { return !has(s, "One-time additions")() })
}

func TestChangeAllAmounts(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=adjust&by=1000")
	s.WaitFor("what changes", has(s, "2 budgets go from $1,800 to $1,980 together.", "Food: $600 becomes $660."))
	enter(s, "Change by", "-10")
	s.WaitFor("what changes now", has(s, "Food: $600 becomes $540."))
	inDrawer(s, "Change amounts")
	s.WaitFor("the message", has(s, "Amounts changed"))
	if got := line(t, api, budgets.View{}, "food").Limit; got != usd(54000) {
		t.Errorf("Food has %v", got)
	}
}

func TestChangeHowToBudget(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=rules")
	s.WaitFor("the rules", has(s, "Plan everything", "Income you count on"))
	s.Press("radio", "Plan everything")
	s.WaitFor("the message", has(s, "Changes saved"))
	s.WaitFor("the method", func() bool { return current(t, api).Method == budgets.ZeroBased })
	s.Press("radio", "A fixed amount a month")
	enter(s, "Amount a month", "3000")
	inDrawer(s, "Save income")
	s.WaitFor("the income", func() bool { return current(t, api).Income.Amount == usd(300000) })
}

func TestTakeATypedIncomeOutAgain(t *testing.T) {
	app, api := household(t)
	typed := func() budgets.Income {
		rules, err := api.Rules(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return rules.Income
	}
	income := typed()
	income.Kind, income.Fixed = budgets.FixedIncome, usd(300000)
	if _, err := api.SetIncome(t.Context(), income); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets?open=rules")
	s.WaitFor("the amount", has(s, "Monthly income you typed", "Your plan counts on it.", "$3,000.00", "Amount a month"))
	inDrawer(s, "Remove amount")
	s.WaitFor("the form for all income", func() bool {
		return has(s, "Amount removed", "Average over this many months")() && !strings.Contains(s.Text(), "Monthly income you typed")
	})
	if now := typed(); now.Kind != budgets.AllIncome || !now.Fixed.IsZero() {
		t.Errorf("the plan counts on %v, %v", now.Kind, now.Fixed)
	}
	s.Press("button", "Undo")
	s.WaitFor("the amount to return", has(s, "Monthly income you typed", "Amount a month"))

	income.Kind = budgets.AllIncome
	if _, err := api.SetIncome(t.Context(), income); err != nil {
		t.Fatal(err)
	}
	s = open(t, app, api, "/budgets?open=rules")
	s.WaitFor("an amount nobody counts on", has(s, "Monthly income you typed", "This is only kept."))
}

func TestSortCategories(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=categories")
	s.WaitFor("the categories", has(s, "Haircuts", "Now and then"))
	selects := s.QueryAll(`[role="dialog"] select`)
	if len(selects) != 4 {
		t.Fatalf("there are %d choices", len(selects))
	}
	selects[2].Change("fixed") // by name: Car, Food, Haircuts, Rent
	s.WaitFor("the change", func() bool {
		for _, category := range kerneltest.All(t, app.Fixture, kernel.Categories) {
			if category.ID == "hair" {
				return category.CategoryClass == "fixed"
			}
		}
		return false
	})
}

func TestAWholeYear(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets")
	s.WaitFor("the month", has(s, "Every budget is on track"))
	s.Press("button", "Year")
	s.WaitFor("the year", has(s, "Your budgets allow $21,600 in 2026", "All budgets", "Expected by bills and goals", "$38 over"))
	if strings.Contains(s.Text(), "$38 over plan") {
		t.Errorf("year cell should read '$38 over' without 'plan'")
	}
	s = open(t, app, api, "/budgets?view=year&year=2026&month=2026-02&open=food")
	s.WaitFor("the budget as it was", has(s, "$38 over."))
}

// The total of a year is exact. When its rounded months come to less or more, one sentence below it names the difference: ten
// dollars a week are $43.33 a month and $520 a year, and twenty are $86.67 and $1,040.
func TestAYearNamesWhatItsRoundedMonthsLeaveOut(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?view=year&year=2026")
	s.WaitFor("the year", has(s, "Your budgets allow $21,600 in 2026"))
	if strings.Contains(s.Text(), "Each month is rounded") {
		t.Error("there is a sentence although nothing is left out")
	}
	for amount, want := range map[int64]string{
		10_00: "Your budgets allow $22,120 in 2026, and |Each month is rounded. Over the year that leaves out $0.04, which the total includes.",
		20_00: "Your budgets allow $22,640 in 2026, and |Each month is rounded. Over the year that adds $0.04, which the total leaves out.",
	} {
		app, api := household(t)
		kerneltest.Seed(t, app.Fixture, kernel.Budgets,
			domain.Budget{ID: "hair", Name: "Haircuts", CategoryID: "hair", OwnerID: budgets.Shared, Period: domain.PeriodWeekly, Limit: usd(amount)})
		s := open(t, app, api, "/budgets?view=year&year=2026")
		s.WaitFor("the total and the difference", has(s, strings.Split(want, "|")...))
	}
}

func TestCoverAllUsesPeriodStartAndOffersOnlyWhatCanGive(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "hair", Name: "Haircuts", CategoryID: "hair", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(4000)})
	s := open(t, app, api, "/budgets?month=2026-02&cover=all")
	s.WaitFor("period start label", has(s, "Only the period that starts Feb 1"))
	if strings.Contains(s.Text(), "starts today") {
		t.Errorf("Cover all should say period start date, not 'starts today'")
	}

	next := func() bool { return strings.Contains(s.Text(), "The next period of the budget") }
	if !next() {
		t.Error("the next period can give, and is not offered")
	}

	// Food keeps what it has left or misses, so its next period cannot lend anything.
	form, err := api.Form(t.Context(), "food", date(2, 1))
	if err != nil {
		t.Fatal(err)
	}
	form.CarryOver = true
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}); err != nil {
		t.Fatal(err)
	}
	s = open(t, app, api, "/budgets?month=2026-02&cover=all")
	s.WaitFor("who gives", has(s, "Budgets that give"))
	if next() {
		t.Error("the next period of a budget that carries over is offered, and refused afterwards")
	}
}

// What becomes of what is left is said for budgets that carry over and are over, and for money that came from nowhere.
func TestFinishAMonthSaysWhereItGoes(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	if _, err := api.SetPoolLeftover(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	february := time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)
	forms, err := api.Forms(t.Context(), february)
	if err != nil {
		t.Fatal(err)
	}
	for _, form := range forms {
		switch form.Name {
		case "Food":
			form.CarryOver, form.Day = true, february
			_, err = api.Edit(t.Context(), budgets.Edit{Draft: form.Draft, Stamp: form.Stamp})
		case "Car":
			_, err = api.Raise(t.Context(), budgets.Raise{ID: form.ID, Stamp: form.Stamp, Day: february, Amount: usd(1000)})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	s := open(t, app, api, "/budgets?month=2026-02&open=close")
	s.WaitFor("where it goes", has(s, "Your budgets have $22 left.", "$10 of it was added this month from nowhere, so it is not passed on.",
		"The budgets that carry over start the next month $38 lower.", "The rest is added to the income of the next month."))
}

func TestFinishMonthLeftoverNoteAndDecideCount(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "weekly", Name: "Coffee", CategoryID: "hair", OwnerID: budgets.Shared, Period: domain.PeriodWeekly, Limit: usd(2500)})
	s := open(t, app, api, "/budgets?month=2026-02&open=close")
	s.WaitFor("monthly note", has(s, "Only monthly budgets can move what is left."))
}
