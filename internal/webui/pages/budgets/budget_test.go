// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// enter puts an amount into a field at once, as pasting does. What the kernel says about it can
// arrive between two keys, and in a native build it does.
func enter(s *webuitest.Screen, label, amount string) { s.Field(label).Input(amount) }

// line is a budget as the kernel shows it for a stretch of time.
func line(t *testing.T, api budgets.API, view budgets.View, id string) budgets.Line {
	t.Helper()
	page, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(page.Budgets, func(l budgets.Line) bool { return l.ID == id })
	if i < 0 {
		return budgets.Line{}
	}
	return page.Budgets[i]
}

// inDrawer presses a button of the drawer. The page behind it may have one with the same name.
func inDrawer(s *webuitest.Screen, name string) {
	pressed := false
	s.WaitFor("the button "+name+" of the drawer", func() bool {
		for _, button := range s.QueryAll(`[role="dialog"] button`) {
			_, disabled := button.Attr("disabled")
			busy, _ := button.Attr("aria-busy")
			if !pressed && strings.TrimSuffix(button.Text(), "▾") == name && !disabled && busy != "true" {
				button.Click()
				pressed = true
			}
		}
		return pressed
	})
}

var february = budgets.View{From: date(2, 1), To: date(2, 28)}

// spare is a budget with $50 left in February.
func spare(t *testing.T, app *webuitest.App) {
	t.Helper()
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "car", Name: "Car", CategoryID: "car", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(10000)})
}

func TestReadABudget(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?month=2026-02&open=food")
	s.WaitFor("the budget", has(s, "$38 over.", "$638.00 of $600.00", "Set amount", "$600.00", "Where it went", "Earlier periods", "January 2026", "$290.00 left", "Without a name", "Counts", "Every month"))
	s.WaitFor("the way to help it", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 1 })
	inDrawer(s, "Edit")
	s.WaitFor("its form", has(s, "Edit budget", "Counts from Feb 1 on"))
}

func TestReadABudgetThatIsGone(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=nothing")
	s.WaitFor("the news", has(s, "This no longer exists"))
	inDrawer(s, "Close")
	s.WaitFor("the drawer to close", closed(s))
}

func TestAddABudget(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets")
	s.Press("button", "Make a budget: Haircuts")
	s.WaitFor("the form", has(s, "What is it for?", "You usually spend about"))
	enter(s, "Amount", "60")
	inDrawer(s, "Add budget")
	s.WaitFor("the message", has(s, "Budget added"))
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("its bar", has(s, "of $60"))
	s.Press("button", "Undo")
	s.WaitFor("the budget to go", func() bool { return len(current(t, api).Budgets) == 2 })
}

func TestTheKeyToAddABudget(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets")
	// The key adds nothing until the page knows whether this person may add a budget.
	s.WaitFor("the budgets", has(s, "Food", "Add budget"))
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "n"})
	s.WaitFor("the form", has(s, "What is it for?"))
}

func TestCountItInABudgetThatExists(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets")
	s.Press("button", "Make a budget: Haircuts")
	s.WaitFor("the form", has(s, "Count it in", "What is it for?"))
	s.Press("radio", "Food")
	s.WaitFor("what changes", has(s, "Food then counts ", " as well, in earlier periods too. Its amount stays as it is"))
	if strings.Contains(s.Text(), "What is it for?") {
		t.Error("the fields of a new budget are still there")
	}
	inDrawer(s, "Add to Food")
	s.WaitFor("the message", has(s, "Changes saved"))
	food := func() budgets.Line {
		lines := current(t, api).Budgets
		return lines[slices.IndexFunc(lines, func(line budgets.Line) bool { return line.ID == "food" })]
	}
	if line := food(); len(line.CategoryIDs) != 2 || line.Base != usd(60000) {
		t.Errorf("it counts %v with %v", line.CategoryIDs, line.Base)
	}
	s.WaitFor("the drawer to close", closed(s))
	s.Press("button", "Undo")
	s.WaitFor("the old budget", func() bool { return len(food().CategoryIDs) == 1 })
}

func TestAddABudgetForSomethingNew(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=new")
	s.WaitFor("the form", has(s, "What is it for?"))
	enter(s, "What is it for?", "Gifts")
	s.Field("What is it for?").KeyDown("Enter")
	enter(s, "Amount", "25")
	inDrawer(s, "Add budget")
	s.WaitFor("the message", has(s, "Budget added"))
	names := []string{}
	for _, category := range kerneltest.All(t, app.Fixture, kernel.Categories) {
		names = append(names, category.Name)
	}
	if !slices.Contains(names, "Gifts") {
		t.Errorf("the categories are %v", names)
	}
}

func TestChangeAnAmount(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?edit=food")
	s.WaitFor("the form", func() bool { return s.Field("Amount").Value() == "600.00" })
	enter(s, "Amount", "650")
	inDrawer(s, "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	s.WaitFor("the budget again", has(s, "$478 left, 13 days left.", "Set amount"))
	if got := line(t, api, february, "food").Limit; got != usd(60000) {
		t.Errorf("February has %v now", got)
	}
}

// changeFood saves another limit for Food, as somebody does in another window.
func changeFood(t *testing.T, api budgets.API, limit int64) {
	t.Helper()
	form, err := api.Form(t.Context(), "food", date(3, 1))
	if err != nil {
		t.Fatal(err)
	}
	form.Amount = usd(limit)
	if _, err := api.Edit(t.Context(), budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}); err != nil {
		t.Fatal(err)
	}
}

func TestSomebodyElseChangedTheBudget(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?edit=food")
	s.WaitFor("the form", func() bool { return s.Field("Amount").Value() == "600.00" })
	changeFood(t, api, 70000)
	s.WaitFor("the new amount, which nobody typed over", func() bool { return s.Field("Amount").Value() == "700.00" })
	enter(s, "Amount", "650")
	changeFood(t, api, 80000)
	s.WaitFor("what changed meanwhile", has(s, "$800"))
	inDrawer(s, "Save changes")
	s.WaitFor("the question", has(s, "Use mine", "Use theirs"))
	if limit := line(t, api, budgets.View{}, "food").Limit; limit != usd(80000) {
		t.Errorf("the budget is %v before anybody has answered", limit)
	}
	s.Press("button", "Use mine")
	s.WaitFor("my amount", func() bool { return line(t, api, budgets.View{}, "food").Limit == usd(65000) })
}

func TestMoveMoney(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	s := open(t, app, api, "/budgets?month=2026-02")
	s.Press("button", "Move money to Food")
	s.WaitFor("what the other budget gives", has(s, "gives $38, $12 left", "All covered. $38 moves now."))
	s.Press("checkbox", "Car")
	s.WaitFor("the free amount", has(s, "$50 free"))
	s.Press("checkbox", "Car")
	s.WaitFor("what it gives again", has(s, "gives $38, $12 left"))
	inDrawer(s, "Move $38")
	s.WaitFor("the message", has(s, "Money moved"))
	if food, car := line(t, api, february, "food"), line(t, api, february, "car"); food.Limit != usd(63800) || car.Limit != usd(6200) {
		t.Errorf("Food has %v and Car %v", food.Limit, car.Limit)
	}
	s.Press("button", "Undo")
	s.WaitFor("the money to go back", func() bool { return line(t, api, february, "food").Limit == usd(60000) })
}

// Money for a budget that is not over came from a budget that was not ticked and did not say what it gives.
func TestTheFormShowsWhichBudgetGives(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "gym", Name: "Gym", CategoryID: "gym", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(4000)})
	ticked := func(s *webuitest.Screen, want ...string) func() bool {
		return func() bool {
			var got []string
			for _, name := range []string{"Car", "Gym"} {
				if on, _ := s.Find("checkbox", name).Attr("aria-checked"); on == "true" {
					got = append(got, name)
				}
			}
			return slices.Equal(got, want)
		}
	}
	s := open(t, app, api, "/budgets?month=2026-02&cover=home")
	s.WaitFor("the form", has(s, "$50 free", "$39.99 free"))
	if !ticked(s)() {
		t.Error("a budget is ticked before there is an amount")
	}
	enter(s, "Amount", "20")
	s.WaitFor("prompt to choose a budget", has(s, "Choose more budgets, or lower the amount."))
	if !ticked(s)() {
		t.Error("a budget is auto-ticked on a proactive move")
	}
	s.Press("checkbox", "Car")
	s.WaitFor("who gives it", has(s, "gives $20, $30 left", "All covered. $20 moves now."))
	s.WaitFor("the tick of the one that gives", ticked(s, "Car"))
	s.Press("checkbox", "Gym")
	s.WaitFor("both ticks", ticked(s, "Car", "Gym"))
	s.Press("checkbox", "Car")
	s.WaitFor("only the other one", has(s, "$50 free", "gives $20, $20 left"))
	s.Press("checkbox", "Gym")
	s.WaitFor("nobody gives", func() bool { return has(s, "$50 free", "$39.99 free")() && !has(s, "All covered")() })
	if !ticked(s)() {
		t.Error("the money comes from a budget that nobody ticked")
	}
	s.Press("checkbox", "Gym")
	s.WaitFor("that one again", has(s, "gives $20, $20 left"))
	inDrawer(s, "Move $20")
	s.WaitFor("the message", has(s, "Money moved"))
	if car, gym := line(t, api, february, "car"), line(t, api, february, "gym"); car.Limit != usd(10000) || gym.Limit != usd(2000) {
		t.Errorf("Car has %v and the gym %v", car.Limit, gym.Limit)
	}
}

func TestTooLittleToMove(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	s := open(t, app, api, "/budgets?month=2026-02&cover=food")
	s.WaitFor("the form", has(s, "gives $38, $12 left"))
	enter(s, "Amount", "80")
	s.WaitFor("what is missing", has(s, "$50 can move now. $30 is still missing."))
	inDrawer(s, "Move $50")
	s.WaitFor("the partial move", has(s, "Money moved"))
	if food, car := line(t, api, february, "food"), line(t, api, february, "car"); food.Limit != usd(65000) || car.Limit != usd(5000) {
		t.Errorf("Food has %v and Car %v", food.Limit, car.Limit)
	}
}

// A budget that gives all it can keeps a cent, because it needs a limit, and the form says why. One that spent something
// can give all it has left, and one that gives less has more than a cent.
func TestTheNoteAboutTheCentThatStays(t *testing.T) {
	const note = "A tiny amount stays in each budget so it stays active."
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "gym", Name: "Gym", CategoryID: "gym", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(4000)})
	s := open(t, app, api, "/budgets?month=2026-02&cover=food")
	s.WaitFor("what it gives", has(s, "gives $38, $2 left"))
	if strings.Contains(s.Text(), note) {
		t.Error("it says that a tiny amount stays when $2 do")
	}
	enter(s, "Amount", "80")
	s.WaitFor("the cent that stays", has(s, "gives $39.99, $0.01 left", note))

	app, api = household(t)
	spare(t, app)
	s = open(t, app, api, "/budgets?month=2026-02&cover=food")
	s.WaitFor("the form", has(s, "gives $38, $12 left"))
	enter(s, "Amount", "80")
	s.WaitFor("all that is left", has(s, "gives $50, $0 left"))
	if strings.Contains(s.Text(), note) {
		t.Error("it says that a tiny amount stays when nothing does")
	}
}

func TestAllowMore(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?month=2026-02&cover=food")
	s.WaitFor("what happens", has(s, "Food may spend $38 more."))
	inDrawer(s, "Allow $38 more")
	s.WaitFor("the message", has(s, "Money moved"))
	if got := line(t, api, february, "food"); got.Limit != usd(63800) || got.Raised != usd(3800) {
		t.Errorf("Food has %v, raised by %v", got.Limit, got.Raised)
	}
}

func TestMoveMoneyToAll(t *testing.T) {
	app, api := household(t)
	spare(t, app)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "hair", Name: "Haircuts", CategoryID: "hair", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(4000)})
	s := open(t, app, api, "/budgets?month=2026-02")
	s.WaitFor("what is over", has(s, "2 budgets need a look"))
	s = open(t, app, api, "/budgets?month=2026-02&cover=all")
	s.WaitFor("what the other budget gives", has(s, "gives $43, $7 left"))
	inDrawer(s, "Move $43")
	s.WaitFor("the money", func() bool { return line(t, api, february, "hair").Limit == usd(4500) })
}

func TestRemoveABudget(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=food")
	s.WaitFor("the budget", has(s, "Where it went"))
	inDrawer(s, "More")
	s.WaitFor("both delete entries", has(s, "Delete budget", "Delete from past months too"))
	s.Press("menuitem", "Delete budget")
	s.WaitFor("the message", has(s, "Budget deleted. Past months keep it."))
	s.WaitFor("the drawer to close", closed(s))
	s.Press("button", "Undo")
	s.WaitFor("the budget to return", func() bool { return len(current(t, api).Budgets) == 2 })
}

func TestRemoveABudgetFromPastMonthsAndWithoutHistory(t *testing.T) {
	t.Run("with past months", func(t *testing.T) {
		app, api := household(t)
		s := open(t, app, api, "/budgets?open=food")
		s.WaitFor("the budget", has(s, "Where it went"))
		inDrawer(s, "More")
		s.WaitFor("history entry", has(s, "Delete from past months too"))
		s.Press("menuitem", "Delete from past months too")
		s.WaitFor("the message", has(s, "Budget deleted, from past months too. Its transactions stay."))
		s.WaitFor("the drawer to close", closed(s))
	})

	t.Run("without past months", func(t *testing.T) {
		app, api := household(t)
		kerneltest.Seed(t, app.Fixture, kernel.Budgets,
			domain.Budget{ID: "newbie", Name: "Newbie", CategoryID: "car", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(10000), EffectiveFrom: date(3, 1)})
		s := open(t, app, api, "/budgets?open=newbie")
		s.WaitFor("the budget", has(s, "Details"))
		inDrawer(s, "More")
		s.Press("menuitem", "Delete budget")
		s.WaitFor("the message", has(s, "Budget deleted. Its transactions stay."))
		s.WaitFor("the drawer to close", closed(s))
	})
}

func TestViewersReadABudget(t *testing.T) {
	app, api := household(t)
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/budgets?open=food")
	s.WaitFor("the budget", has(s, "Where it went"))
	for _, name := range []string{"Edit", "Move money", "Add budget", "Make a budget"} {
		if strings.Contains(s.Text(), name) {
			t.Errorf("a viewer is offered %q", name)
		}
	}
	s = open(t, app, api, "/budgets?edit=food")
	s.WaitFor("the page", has(s, "Every budget is on track"))
	s.WaitFor("viewer refusal notice", has(s, "records, but not change them"))
	if !closed(s)() {
		t.Error("a form opened")
	}
}

func TestBudgetsOfOneMember(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "ben-car", Name: "Ben’s car", CategoryID: "car", OwnerID: "ben", Scope: domain.ScopeIndividual, Period: domain.PeriodMonthly, Limit: money.New(9000, "USD")})
	s := open(t, app, api, "/budgets?member=ana")
	s.WaitFor("shared budgets", has(s, "Food", "Rent"))
	if strings.Contains(s.Text(), "Ben’s car, ") {
		t.Error("Ana sees the budget of Ben")
	}
}

func TestBudgetDrawerCrossLinksAndSetToUsual(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "jan-big", AccountID: "checking", CategoryID: "food", Payee: "Market", Date: date(1, 10), Amount: usd(-80000)},
		domain.Transaction{ID: "feb-shop", AccountID: "checking", CategoryID: "food", Payee: "FreshMart", Date: date(2, 10), Amount: usd(-1000)},
	)
	s := open(t, app, api, "/budgets?month=2026-02&open=food")
	s.WaitFor("drawer loaded", has(s, "Where it went", "Earlier periods", "Counts"))
	if links := s.QueryAll(`[role="dialog"] a[href="/categories?open=food"]`); len(links) != 1 {
		t.Errorf("expected 1 counted category link, got %d", len(links))
	}
	if links := s.QueryAll(`[role="dialog"] a[href="/transactions?budget=food&from=2026-01-01&to=2026-01-31"]`); len(links) != 1 {
		t.Errorf("expected 1 earlier period link, got %d", len(links))
	}
	if links := s.QueryAll(`[role="dialog"] a[href="/transactions?budget=food&from=2026-02-01&shop=FreshMart&to=2026-02-28"]`); len(links) != 1 {
		var got []string
		for _, a := range s.QueryAll(`[role="dialog"] a`) {
			if h, ok := a.Attr("href"); ok {
				got = append(got, h)
			}
		}
		t.Errorf("expected 1 shop link, got %d; links=%v", len(links), got)
	}
	inDrawer(s, "Set to $1,110 from February 2026 on")
	s.WaitFor("toast", has(s, "Budget set to $1,110"))
	s.Press("button", "Undo")
	s.WaitFor("restored", has(s, "Set amount", "$600.00"))
}

func TestPastTargetDateSaysPassed(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{
			ID: "trip", Name: "Trip", CategoryID: "car", OwnerID: budgets.Shared,
			Period: domain.PeriodMonthly, Limit: usd(10000),
			TargetKind: domain.TargetByDate, TargetAmount: usd(50000),
			TargetDate: time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC),
		})
	s := open(t, app, api, "/budgets?open=trip")
	s.WaitFor("passed target date", has(s, "Jan 1, 2020 (passed)"))
}

func TestEndedBudgetHidesSetToUsualAndSaysDeleted(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "jan-big", AccountID: "checking", CategoryID: "food", Payee: "Market", Date: date(1, 10), Amount: usd(-80000)},
	)
	for _, b := range kerneltest.All(t, app.Fixture, kernel.Budgets) {
		if b.ID == "food" {
			b.EndedOn = date(3, 1)
			kerneltest.Seed(t, app.Fixture, kernel.Budgets, b)
		}
	}

	s := open(t, app, api, "/budgets?month=2026-02&open=food")
	s.WaitFor("drawer loaded", has(s, "Where it went"))
	if strings.Contains(s.Text(), "from February 2026 on") || len(s.QueryAll(`[role="dialog"] #set-usual`)) > 0 {
		t.Errorf("ended budget still offers Set to usual: %s", s.Text())
	}
	if !strings.Contains(s.Text(), "You deleted this budget. It stays in the months before.") {
		t.Errorf("ended budget missing deleted notice: %s", s.Text())
	}
}

func TestBudgetWithoutRateOffersAddRate(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "chf", Name: "CHF", Type: domain.TypeChecking, Currency: "CHF", OwnerID: budgets.Shared})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "chf-food", AccountID: "chf", CategoryID: "food", Payee: "Kiosk", Date: date(2, 10), Amount: money.New(-900, "CHF")})
	s := open(t, app, api, "/budgets?month=2026-02&open=food")
	s.WaitFor("missing rate text", has(s, "Add an exchange rate for CHF"))
	links := s.QueryAll(`[role="dialog"] a[href="/settings?view=currencies"]`)
	if len(links) != 1 || strings.TrimSpace(links[0].Text()) != "Add rate" {
		t.Fatalf("expected Add rate link in drawer, got %d links: %s", len(links), s.Text())
	}

	app.Identity.Become(domain.RoleViewer)
	app.Tell(t.Context(), "household.use")
	s.WaitFor("viewer hides Add rate", func() bool {
		return len(s.QueryAll(`[role="dialog"] a[href="/settings?view=currencies"]`)) == 0
	})
}

func TestSetAsideBillShowsWholeAmount(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "club", Label: "Warehouse club", CategoryID: "food", AccountID: "checking",
		Amount: usd(-12000), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true,
		FirstDue: date(6, 15), NextDue: date(6, 15),
	})
	s := open(t, app, api, "/budgets?month=2026-03&open=food")
	s.WaitFor("bill listed", has(s, "Warehouse club"))
	if !strings.Contains(s.Text(), "This period's part of $120") {
		t.Fatalf("expected set-aside note with whole bill amount, got: %s", s.Text())
	}
}
