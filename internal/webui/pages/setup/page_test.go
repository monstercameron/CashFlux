// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package setup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func fresh() *example { return pretend().(*example) }

// started is a household with something of everything: a large amount, a long name, a debt, and an
// account in a currency without an exchange rate.
func started(app *webuitest.App) *example {
	e := fresh()
	account := func(id, name, kind string, amount int64, code string, owed bool) accounts.Draft {
		out := accounts.Draft{ID: id, Start: &accounts.Start{Amount: money.New(amount, code), Owed: owed}}
		out.Name = name
		for _, k := range kinds {
			if string(k.Type) == kind {
				out.Type = k.Type
			}
		}
		return out
	}
	e.currency, e.week = "USD", "sunday"
	e.accounts = []accounts.Draft{
		account("everyday", "Everyday Checking", "checking", 243118, "USD", false),
		account("rainy", "Emergency savings for the house in the mountains", "savings", 1284500000, "USD", false),
		account("chalet", "Chalet account", "savings", 90000, "CHF", false),
		account("sapphire", "Sapphire Card", "credit_card", 61240, "USD", true),
	}
	e.pay = []recurring.Draft{{ID: "job", Name: "Paycheck", Amount: money.New(215000, "USD"), Cadence: "biweekly", NextDue: app.Today().AddDate(0, 0, 2)}}
	e.bills = []recurring.Draft{
		{ID: "car", Name: "Car insurance", Amount: money.New(48000, "USD"), Cadence: "quarterly", NextDue: app.Today().AddDate(0, 0, 40)},
		{ID: "rent", Name: "Rent", Amount: money.New(140000, "USD"), Cadence: "monthly", NextDue: app.Today().AddDate(0, 0, 14)},
	}
	e.people = []setup.Person{{ID: "maya", Name: "Maya"}, {ID: "ben", Name: "Ben"}}
	e.categories = starters
	return e
}

func open(t *testing.T, app *webuitest.App, area Area, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/setup", address, Page(area), Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

// focused is the text of what has the focus.
func focused(s *webuitest.Screen) string {
	if id := s.FocusedID(); id != "" && len(s.QueryAll("#"+id)) > 0 {
		return s.QueryAll("#" + id)[0].Text()
	}
	return ""
}

func hasNot(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

type countingArea struct {
	Area
	accountsCalls int
	spendCalls    int
}

func (c *countingArea) Accounts(ctx context.Context) (accounts.Page, error) {
	c.accountsCalls++
	return c.Area.Accounts(ctx)
}

func (c *countingArea) Spendable(ctx context.Context) (dashboard.Spendable, error) {
	c.spendCalls++
	return c.Area.Spendable(ctx)
}

func TestSetupSkipsAccountsAndSpendWhenUnused(t *testing.T) {
	app := webuitest.New(t)
	e := started(app)
	e.sample = true
	counted := &countingArea{Area: e}
	s := open(t, app, counted, "/setup")
	s.WaitFor("the sample page", has(s, "sample"))
	if counted.accountsCalls != 0 || counted.spendCalls != 0 {
		t.Fatalf("sample setup called Accounts=%d Spendable=%d, want 0/0", counted.accountsCalls, counted.spendCalls)
	}

	e2 := started(app)
	counted2 := &countingArea{Area: e2}
	s2 := open(t, app, counted2, "/setup?view=categories")
	s2.WaitFor("categories step", has(s2, "categories"))
	if counted2.accountsCalls != 0 || counted2.spendCalls != 0 {
		t.Fatalf("categories step called Accounts=%d Spendable=%d, want 0/0", counted2.accountsCalls, counted2.spendCalls)
	}
}

// The whole way: one amount gives the first answer, each answer leads on, and nothing jumps ahead
// before it was seen.
func TestFromNothingToSetUp(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	s := open(t, app, e, "/setup")
	s.WaitFor("the first question", has(s, "What is in the account you pay from?"))
	s.WaitFor("the place", has(s, "Step 1 of 5"))
	s.WaitFor("what is kept", has(s, "This version does not save yet"))
	if got := s.Field("Currency").Value(); got != "" || !hasNot(s, "A guess")() {
		t.Errorf("without a region %q was guessed", got)
	}
	s.Fill("How much is in it now?", "2,431.18")
	s.Press("button", "Add account")
	s.WaitFor("the currency is asked for", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Field("Currency").Change("GBP")
	s.Press("button", "Add account")
	s.WaitFor("the first answer", has(s, "Before your bills, you can spend £2,431.18 until Mar 31."))
	s.WaitFor("the same step", has(s, "Step 1 of 5"))
	if strings.Count(s.Text(), "Checking") != 1 {
		t.Errorf("the account is called by its kind, and the kind is said again: %s", s.Text())
	}
	s.Press("button", "Next: your bills")

	s.WaitFor("the bills", has(s, "Add your largest bills, to see what is really left."))
	s.Fill("What is it?", "Rent")
	s.Fill("How much is it?", "1400")
	s.Fill("When is it due next?", app.Today().AddDate(0, 0, 9).Format(time.DateOnly))
	s.Press("button", "Add bill")
	s.WaitFor("what is really left", has(s, "You can spend £1,031.18 until Mar 31."))
	s.WaitFor("the bill to be known", has(s, "You have added 1 bill. Rent is next: £1,400, due Mar 27."))
	s.Press("button", "Next: your pay")

	s.WaitFor("the pay", has(s, "Say when you are paid next, to see what comes in."))
	s.Fill("How much do you get?", "2150")
	s.Fill("When is the next one?", app.Today().AddDate(0, 0, 2).Format(time.DateOnly))
	s.Press("button", "Add pay")
	s.WaitFor("the pay to be known", has(s, "The next £2,150 arrives Friday."))
	s.Press("button", "Next: your categories")

	s.WaitFor("the categories", has(s, "Start with these, and untick what you do not need."))
	s.Press("button", "Add 4 categories")
	s.WaitFor("the categories to be known", has(s, "You have 4 categories."))
	s.Press("button", "Next: who shares it")

	s.WaitFor("the people", has(s, "Start with your own name."))
	s.Fill("Your name", "Maya")
	s.Press("button", "Add person")
	s.WaitFor("the first person", has(s, "So far it is only Maya."))
	s.WaitFor("the focus on the answer, not lost with the form", func() bool { return strings.HasPrefix(focused(s), "So far it is only Maya.") })
	s.Fill("Name", "Ben")
	s.Press("button", "Add person")
	s.WaitFor("the second person", has(s, "2 people share this household."))
	s.Find("button", "Go to Home")

	if e.currency != "GBP" || len(e.accounts) != 1 || e.accounts[0].Name != "Checking" || !e.accounts[0].Start.Amount.Equal(money.New(243118, "GBP")) || !e.accounts[0].Start.Now || e.accounts[0].Start.Text != "Balance correction" {
		t.Errorf("%s, accounts %+v", e.currency, e.accounts)
	}
	if len(e.pay) != 1 || e.pay[0].Cadence != "biweekly" || e.pay[0].AccountID != e.accounts[0].ID || !e.pay[0].Amount.Equal(money.New(215000, "GBP")) {
		t.Errorf("pay %+v", e.pay)
	}
	if len(e.bills) != 1 || e.bills[0].Cadence != "monthly" || !e.bills[0].Amount.Equal(money.New(140000, "GBP")) {
		t.Errorf("bills %+v", e.bills)
	}
}

// inRegion is a household whose browser names a region.
type inRegion struct{ *example }

func (r inRegion) Page(ctx context.Context, _ setup.View) (setup.Page, error) {
	return r.example.Page(ctx, setup.View{Languages: []string{"de-CH"}})
}

// The currency of the region is chosen already and called a guess. Another one reads the amount again.
func TestTheCurrencyIsAGuess(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	s := open(t, app, inRegion{e}, "/setup")
	s.WaitFor("the guess", has(s, "A guess from your region: choose another one here. Weeks start on Monday"))
	if got := s.Field("Currency").Value(); got != "CHF" {
		t.Errorf("the field has %q", got)
	}
	s.Fill("How much is in it now?", "5000")
	s.Field("Currency").Change("JPY")
	s.Press("button", "Add account")
	s.WaitFor("the answer", has(s, "you can spend ¥5,000 until"))
	if e.currency != "JPY" || e.week != "monday" || !e.accounts[0].Start.Amount.Equal(money.New(5000, "JPY")) {
		t.Errorf("%s, %s, %+v", e.currency, e.week, e.accounts[0].Start)
	}
}

// Whoever leaves the accounts for later settles the currency with the first pay or bill (#464).
func TestTheCurrencyComesWithTheFirstAmount(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	s := open(t, app, inRegion{e}, "/setup?view=pay")
	s.WaitFor("the guess", has(s, "A guess from your region: choose another one here."))
	s.Fill("How much do you get?", "2500")
	s.Fill("When is the next one?", app.Today().AddDate(0, 0, 2).Format(time.DateOnly))
	s.Press("button", "Add pay")
	s.WaitFor("the pay", func() bool { return e.has(1, 0) })
	if e.currency != "CHF" || !e.pay[0].Amount.Equal(money.New(250000, "CHF")) {
		t.Errorf("%s, %+v", e.currency, e.pay)
	}

	app, e = webuitest.New(t), fresh()
	s = open(t, app, e, "/setup?view=bills")
	s.WaitFor("the question", has(s, "Add bill"))
	s.Fill("What is it?", "Rent")
	s.Fill("How much is it?", "1400")
	s.Fill("When is it due next?", app.Today().AddDate(0, 0, 9).Format(time.DateOnly))
	s.Press("button", "Add bill")
	s.WaitFor("the currency is asked for", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Field("Currency").Change("JPY")
	s.Press("button", "Add bill")
	s.WaitFor("the bill", func() bool { return e.has(0, 1) })
	if e.currency != "JPY" || !e.bills[0].Amount.Equal(money.New(1400, "JPY")) {
		t.Errorf("%s, %+v", e.currency, e.bills)
	}
}

// Once something is saved in the main currency, the first account takes it, and one press leads to
// where it is changed (#737).
func TestTheCurrencyWasDecidedInSettings(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	e.currency, e.week, e.fixed = "EUR", "saturday", true
	s := open(t, app, inRegion{e}, "/setup")
	s.WaitFor("the main currency", has(s, "Your main currency is Euro."))
	if way, _ := s.Find("link", "Change the main currency").Attr("href"); way != mainCurrency {
		t.Errorf("the way leads to %q", way)
	}
	if has(s, "A guess from your region")() {
		t.Error("the currency is asked for, although it cannot be changed here")
	}
	s.Fill("How much is in it now?", "612.40")
	s.Press("button", "Add account")
	s.WaitFor("the answer", has(s, "you can spend €612.40 until"))
	if e.week != "saturday" || !e.accounts[0].Start.Amount.Equal(money.New(61240, "EUR")) {
		t.Errorf("weeks from %s, %+v", e.week, e.accounts[0].Start)
	}
}

// The currency can become fixed while the form is open, for example in another window.
func TestTheCurrencyWasDecidedMeanwhile(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	s := open(t, app, inRegion{e}, "/setup")
	s.WaitFor("the guess", has(s, "A guess from your region"))
	e.mu.Lock()
	e.currency, e.fixed = "EUR", true
	e.mu.Unlock()
	s.Fill("How much is in it now?", "612.40")
	s.Press("button", "Add account")
	s.WaitFor("the main currency", has(s, "Your main currency is Euro."))
	s.Find("link", "Change the main currency")
	s.WaitFor("why nothing was saved", func() bool {
		alerts := s.QueryAll(`[role="alert"]`)
		return len(alerts) == 1 && strings.Contains(alerts[0].Text(), "Amounts or exchange rates are already saved in this currency.")
	})
	if len(e.accounts) != 0 || s.Field("How much is in it now?").Value() != "612.40" {
		t.Errorf("something was saved, or what was typed is gone: %s", s.Text())
	}
}

// The page says what Home says, in every state, and does not call the first figure the truth.
func TestWhatCanBeSpent(t *testing.T) {
	app := webuitest.New(t)
	total := func(minor int64, missing ...string) kernel.Total {
		return kernel.Total{Amount: money.New(minor, "USD"), Missing: missing}
	}
	for state, want := range map[dashboard.SpendState]string{
		dashboard.Fine:       "You can spend $412.50 until Mar 31.",
		dashboard.Spent:      "Everything you have is spoken for until Mar 31.",
		"keepShort":          "but $86.20 is missing from what you want to keep.",
		dashboard.GoalsShort: "but $86.20 is missing for goals and planned transfers.",
		dashboard.AsideShort: "Your bills until Mar 31 need $86.20 of the money you set aside for goals.",
		dashboard.Short:      "You are $86.20 short until Mar 31.",
	} {
		e := started(app)
		e.spend = &dashboard.Spendable{State: state, Until: app.Today().AddDate(0, 0, 13), Cash: total(100000), Left: total(41250, "CHF"), Lacking: money.New(8620, "USD")}
		for _, address := range []string{"/setup", "/setup?view=accounts", "/setup?view=bills"} {
			s := open(t, app, e, address)
			s.WaitFor(address+" "+string(state), has(s, want))
			s.WaitFor("what is left out", has(s, "That leaves out amounts in CHF"))
		}
	}
	e := started(app)
	e.spend = &dashboard.Spendable{State: dashboard.Spent, Until: app.Today(), Cash: total(0), Left: total(0)}
	s := open(t, app, e, "/setup")
	s.WaitFor("the last day", has(s, "until the end of today."))
}

// Once the household is saved, the page stops saying that it is not.
func TestWhatIsKept(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	e.saves = true
	s := open(t, app, e, "/setup")
	s.WaitFor("the question", has(s, "That is enough for a first answer."))
	if !hasNot(s, "does not save")() {
		t.Error("the page says that nothing is kept")
	}
}

// What is typed never has a sign; the kind and the switch say which side it is on (#530).
func TestWhichSideABalanceIsOn(t *testing.T) {
	for _, tt := range []struct {
		name, kind, question, turn string
		owed                       bool
		answer                     string
	}{
		{"checking", "checking", "How much is in it now?", "", false, "Before your bills, you can spend $612.40 until Mar 31."},
		{"overdrawn", "checking", "How much is in it now?", "It is overdrawn", true, "Checking is overdrawn by $612.40."},
		{"card", "credit_card", "How much do you owe now?", "", true, "You owe $612.40."},
		{"overpaid card", "credit_card", "How much do you owe now?", "It is in my favor", false, "Your accounts hold $612.40."},
		{"house", "property", "What is it worth now?", "", false, "Your accounts hold $612.40."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app, e := webuitest.New(t), fresh()
			s := open(t, app, e, "/setup?view=accounts")
			s.Field("Kind").Change(tt.kind)
			s.Field("Currency").Change("USD")
			s.Fill(tt.question, "612.40")
			if tt.turn != "" {
				s.Press("switch", tt.turn)
			}
			s.Press("button", "Add account")
			s.WaitFor("the answer", has(s, tt.answer))
			side := "You own"
			if tt.owed {
				side = "You owe"
			}
			s.Find("heading", side)
			if start := e.accounts[0].Start; start.Owed != tt.owed || !start.Amount.Equal(money.New(61240, "USD")) {
				t.Errorf("saved %+v", start)
			}
		})
	}
}

// A switch that is no longer there does not count.
func TestTurnedForgottenWithTheKind(t *testing.T) {
	kinds := []setup.Kind{{Type: "property", Asks: setup.AsksWorth}, {Type: "loan", Asks: setup.AsksOwed, Turns: true}}
	draft := accountDraft{Kind: "property", Amount: new(money.New(1, "USD")), Turned: true}
	if draft.account(accounts.Form{}, "a", kinds).Start.Owed {
		t.Error("a house is owed because the kind before it was turned round")
	}
	draft.Kind = "loan"
	if draft.account(accounts.Form{}, "a", kinds).Start.Owed {
		t.Error("a loan in the person's favor is owed")
	}
}

func TestAccountRefusals(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	s := open(t, app, e, "/setup?view=accounts")
	s.Press("button", "Add account")
	s.WaitFor("the empty amount and currency", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 2 })
	s.Field("Currency").Change("USD")
	s.Fill("How much is in it now?", "-612.40")
	s.Press("button", "Add account")
	s.WaitFor("the refused minus", has(s, "Enter zero or more."))
	if got := s.Field("Currency").Value(); got != "USD" || len(e.accounts) != 0 {
		t.Errorf("the form has %q, %d accounts were added", got, len(e.accounts))
	}
}

// Skipping goes on and saves nothing of what stands in the form (#622).
func TestSkipSavesNothing(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	s := open(t, app, e, "/setup?view=bills")
	s.Press("button", "Skip")
	s.WaitFor("the next step", has(s, "Step 3 of 5"))
	s.Press("button", "Skip")
	s.WaitFor("the categories", has(s, "Step 4 of 5"))
	s.Press("button", "Skip")
	s.WaitFor("the last step", has(s, "Step 5 of 5"))
	if len(e.pay)+len(e.bills)+len(e.categories) != 0 || !e.skipped[setup.Pay] || !e.skipped[setup.Bills] || !e.skipped[setup.Categories] {
		t.Errorf("pay %v, bills %v, skipped %v", e.pay, e.bills, e.skipped)
	}
}

// Everything is ticked at first, the button says how many are added, and only what is ticked is, under
// the name it was given.
func TestCategoriesToStartWith(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	s := open(t, app, e, "/setup?view=categories")
	s.WaitFor("all of them", has(s, "Add 4 categories"))
	if len(e.categories) != 0 {
		t.Error("something was added before anybody pressed the button")
	}
	if got := len(s.QueryAll("h2")); got < 2 || len(s.QueryAll("h3, h4")) > 0 {
		t.Errorf("%d headings are right under the title", got)
	}
	s.Press("checkbox", "Travel")
	s.WaitFor("one less", has(s, "Add 3 categories"))
	s.Press("button", "Change the names")
	s.Fill("Groceries", "Food shop")
	s.WaitFor("the new name beside the box", func() bool { return s.Find("checkbox", "Food shop") != nil })

	s.Fill("Eating out", "Food shop")
	s.Press("button", "Add 3 categories")
	s.WaitFor("the name that is there twice", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) > 0 })
	if len(e.categories) != 0 {
		t.Errorf("added were %+v", e.categories)
	}
	s.Fill("Eating out", "Restaurants")
	s.Press("button", "Add 3 categories")
	s.WaitFor("the answer", has(s, "You have 3 categories."))
	want := []setup.Starter{{Key: "salary", Name: "Salary", Income: true}, {Key: "groceries", Name: "Food shop"}, {Key: "eating-out", Name: "Restaurants"}}
	if !slices.Equal(e.categories, want) {
		t.Errorf("added were %+v", e.categories)
	}
}

func TestEveryAddress(t *testing.T) {
	app := webuitest.New(t)
	for address, want := range map[string][]string{
		"/setup":                          {"Everything is set up.", "US Dollar", "4 accounts", "1 income", "2 bills", "4 categories", "2 people", "Set a budget"},
		"/setup?view=nonsense":            {"Everything is set up."},
		"/setup?view=currency":            {"Step 1 of 5", "in cash and savings"},
		"/setup?view=accounts":            {"You can spend $12,845,551.18 until Mar 31.", "You have $12,847,431.18 in cash and savings and owe $612.40 on cards.", "That leaves out amounts in CHF", "Import a file from your bank", "CHF", "$612.40", "Next: your bills"},
		"/setup?view=accounts&open=new":   {"Name", "How much is in it now?", "Add account", "Cancel"},
		"/setup?view=pay":                 {"The next $2,150 arrives Friday.", "Every two weeks", "Add other income"},
		"/setup?view=pay&open=new":        {"How much do you get?", "Into which account?"},
		"/setup?view=bills":               {"You can spend $12,845,551.18 until Mar 31.", "You have added 2 bills. Rent is next: $1,400, due Apr 1.", "Car insurance", "Every quarter"},
		"/setup?view=bills&open=new":      {"When is it due next?", "Paid from"},
		"/setup?view=categories":          {"You have 4 categories.", "Next: who shares it", "Add another category"},
		"/setup?view=categories&open=new": {"You have 4 categories."},
		"/setup?view=people":              {"2 people share this household.", "Maya", "Ben"},
		"/setup?view=people&open=new":     {"Add person"},
	} {
		s := open(t, app, started(app), address)
		for _, text := range want {
			s.WaitFor(address+" to say "+text, has(s, text))
		}
	}
}

// A form for one more goes back to the list when it is given up.
func TestOneMoreGivenUp(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, started(app), "/setup?view=bills")
	s.Press("button", "Add another bill")
	s.WaitFor("the form", has(s, "When is it due next?"))
	s.Press("button", "Cancel")
	s.WaitFor("the list", has(s, "Car insurance"))
}

// "n" does what the button for another one does, and nothing while something is being typed.
func TestKeyForOneMore(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, started(app), "/setup?view=bills")
	s.WaitFor("the list", has(s, "Car insurance"))
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "n"})
	s.WaitFor("the form", has(s, "When is it due next?"))
}

func TestSampleComesFirst(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	e.sample, e.currency = true, "USD"
	s := open(t, app, e, "/setup?view=accounts")
	s.WaitFor("the notice", has(s, "You are looking at a sample household."))
	if len(s.QueryAll("input")) != 0 {
		t.Error("something can be typed into the sample")
	}
	if has(s, "Save a backup first")() {
		t.Error("a backup of nothing is offered")
	}
	s.Press("button", "Start with your own")
	s.WaitFor("the first step", has(s, "Step 1 of 5"))
}

// What goes with the sample is said before the press, with a number only when it is the whole of it.
func TestWhatGoesWithTheSample(t *testing.T) {
	for _, tt := range []struct {
		name string
		own  setup.Own
		want string
	}{
		{"both", setup.Own{Added: 2, Changed: 1, Mark: "m"}, "with everything you changed in it. You added 2 records. You changed 1 of its records. You can undo this"},
		{"one added", setup.Own{Added: 1, Mark: "m"}, "with everything you changed in it. You added 1 record. You can undo this"},
		{"changes only", setup.Own{Changed: 3, Mark: "m"}, "with everything you changed in it. You changed 3 of its records. You can undo this"},
		{"not known", setup.Own{Added: 1, Unknown: true, Mark: "m"}, "with everything you changed in it. You can undo this"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app, e := webuitest.New(t), fresh()
			e.sample, e.own = true, tt.own
			s := open(t, app, e, "/setup")
			s.WaitFor("what goes", has(s, tt.want))
			s.Find("link", "Save a backup first")
		})
	}
}

// When something was added after the page was read, nothing is removed and the person is told.
func TestMoreThanWasReadIsNotRemoved(t *testing.T) {
	app, e := webuitest.New(t), fresh()
	e.sample, e.own = true, setup.Own{Added: 1, Mark: "one"}
	s := open(t, app, e, "/setup")
	s.WaitFor("what goes", has(s, "You added 1 record."))
	e.mu.Lock()
	e.own = setup.Own{Added: 2, Mark: "two"}
	e.mu.Unlock()
	s.Press("button", "Start with your own")
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
	if !e.sample {
		t.Error("the sample is gone")
	}
}

// With the kernel behind it, the message says how long the way back is open, and the way back works.
func TestTheSampleCanComeBack(t *testing.T) {
	app := webuitest.New(t)
	steps := setup.New(app.Kernel, func(tx *kernel.Tx) (settings.Settings, error) {
		return settings.Settings{BaseCurrency: "USD"}, kernel.Put(tx, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", TargetAmount: money.New(50000, "USD"), CurrentAmount: money.Zero("USD")})
	})
	if _, err := steps.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, &kept{example: fresh(), steps: steps}, "/setup")
	s.WaitFor("the notice", has(s, "You are looking at a sample household."))
	s.Press("button", "Start with your own")
	s.WaitFor("the message", has(s, "Sample household removed"))
	s.Press("button", "Undo")
	s.WaitFor("the sample again", has(s, "You are looking at a sample household."))
}

// kept is the example with a sample household that the kernel really keeps.
type kept struct {
	*example
	steps setup.API
}

func (k *kept) Page(ctx context.Context, view setup.View) (setup.Page, error) {
	return k.steps.Page(ctx, view)
}

func (k *kept) StartOwn(ctx context.Context, mark string) (kernel.Receipt, error) {
	return k.steps.StartOwn(ctx, mark)
}

func TestViewersAreNotAsked(t *testing.T) {
	app, e := webuitest.New(t), started(webuitest.New(t))
	e.viewer = true
	s := open(t, app, e, "/setup")
	s.WaitFor("the explanation", has(s, "Somebody else sets this up"))
	if len(s.QueryAll("input, select")) != 0 || !hasNot(s, "Step")() {
		t.Error("a viewer is asked")
	}
}

func TestWhatWasSkippedIsNotCalledDone(t *testing.T) {
	app := webuitest.New(t)
	e := started(app)
	e.people, e.skipped[setup.People] = e.people[:1], true
	s := open(t, app, e, "/setup")
	s.WaitFor("the answer", has(s, "That is enough to start. What you skipped can wait."))
	s.WaitFor("the reading", has(s, "Skipped"))
}

// books is the example with accounts that are really kept by the kernel.
type books struct {
	*example
	kept   accounts.API
	broken bool
}

func (b *books) Page(ctx context.Context, view setup.View) (setup.Page, error) {
	page, err := b.example.Page(ctx, view)
	known, failed := b.kept.Page(ctx, accounts.View{By: accounts.ByKind})
	page.Steps[1].Done, page.Steps[1].Count = known.Accounts > 0, known.Accounts
	return page, errors.Join(err, failed)
}

func (b *books) Accounts(ctx context.Context) (accounts.Page, error) {
	return b.kept.Page(ctx, accounts.View{By: accounts.ByKind})
}

func (b *books) AccountForm(ctx context.Context) (accounts.Form, error) { return b.kept.Form(ctx, "") }

func (b *books) AddAccount(ctx context.Context, draft accounts.Draft) (kernel.Receipt, error) {
	if b.broken {
		b.broken = false
		return kernel.Receipt{}, errors.New("the disk is full")
	}
	return b.kept.Add(ctx, draft)
}

func (b *books) AddFirstAccount(ctx context.Context, _ setup.WeekStart, draft accounts.Draft) (kernel.Receipt, error) {
	return b.AddAccount(ctx, draft)
}

// With the kernel behind it, a card is a debt that is stored below zero, adding it can be undone, and
// a failure costs nobody what they typed.
func TestAgainstTheKernelsAccounts(t *testing.T) {
	app := webuitest.New(t)
	b := &books{example: fresh(), kept: accounts.New(app.Kernel), broken: true}
	s := open(t, app, b, "/setup?view=accounts")
	s.Field("Kind").Change("credit_card")
	s.Field("Currency").Change("USD")
	s.Fill("How much do you owe now?", "612.40")
	s.Press("button", "Add account")
	s.WaitFor("the failure", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
	if got := s.Field("How much do you owe now?").Value(); got != "612.40" {
		t.Errorf("the form lost the amount: %q", got)
	}
	s.Press("button", "Add account")
	s.WaitFor("the answer", has(s, "You owe $612.40."))
	s.WaitFor("the message", has(s, "Account added"))
	stored, err := kernel.Query(t.Context(), app.Kernel, func(r kernel.Reader) ([]int64, error) {
		list, err := kernel.List(r, kernel.Accounts)
		var amounts []int64
		for _, a := range list {
			amounts = append(amounts, a.OpeningBalance.Amount)
		}
		return amounts, err
	})
	if err != nil || !slices.Equal(stored, []int64{-61240}) {
		t.Errorf("stored %v, %v", stored, err)
	}
	s.Press("button", "Undo")
	s.WaitFor("the question again", has(s, "What is in the account you pay from?"))
}

func TestAlwaysSelectedDropdownsHaveNoChooseOnePlaceholder(t *testing.T) {
	e := fresh()
	e.currency, e.fixed = "USD", true
	s := open(t, webuitest.New(t), e, "/setup")
	s.WaitFor("kind select", func() bool { return len(s.QueryAll("select")) >= 1 })
	for _, opt := range s.QueryAll("select option") {
		if strings.TrimSpace(opt.Text()) == "Choose one" {
			t.Errorf("/setup always-selected dropdown contains redundant Choose one option")
		}
	}
	e2 := fresh()
	e2.currency, e2.fixed = "USD", true
	s2 := open(t, webuitest.New(t), e2, "/setup?view=pay")
	s2.WaitFor("pay form", has(s2, "Add pay"))
	for _, opt := range s2.QueryAll("select option") {
		if strings.TrimSpace(opt.Text()) == "Choose one" {
			t.Errorf("/setup?view=pay always-selected dropdown contains redundant Choose one option")
		}
	}
}

// Report R7-S8-1: Setup overview and accounts steps must also name bills due in
// the seven days after period end (matching Home) without repeating them on the
// Bills step when the next-bill sentence already names the same bill.
func TestSetupNamesBillsDueAfterPeriodEnd(t *testing.T) {
	dec27 := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	dec31 := time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)
	jan1 := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)

	app := webuitest.New(t)
	app.Clock.Set(dec27)
	e := started(app)
	e.today = dec27
	e.bills = []recurring.Draft{{ID: "rent", Name: "Rent", Amount: money.New(90000, "USD"), Cadence: "monthly", NextDue: jan1}}
	e.spend = &dashboard.Spendable{
		State: dashboard.Fine,
		Until: dec31,
		Cash:  kernel.Total{Amount: money.New(185000, "USD")},
		Left:  kernel.Total{Amount: money.New(185000, "USD")},
		After: &dashboard.ComingAfter{
			First: dashboard.Bill{ID: "recurring:rent", RecurringID: "rent", Name: "Rent", Amount: money.New(90000, "USD"), Due: jan1},
			Count: 1,
			Total: kernel.Total{Amount: money.New(90000, "USD")},
		},
	}

	s := open(t, app, e, "/setup")
	s.WaitFor("overview names upcoming rent", has(s, "Rent of $900 is due Friday."))

	sAcc := open(t, app, e, "/setup?view=accounts")
	sAcc.WaitFor("accounts step names upcoming rent", has(sAcc, "Rent of $900 is due Friday."))

	sBills := open(t, app, e, "/setup?view=bills")
	sBills.WaitFor("bills step shows next bill", has(sBills, "Rent is next: $900, due Friday."))
	if strings.Contains(sBills.Text(), "Rent of $900 is due Friday.") {
		t.Errorf("bills step repeated the same upcoming bill twice: %s", sBills.Text())
	}
}

// A bill that was entered with a day that has passed is not the next one.
func TestSetupWithABillWhoseDayHasPassed(t *testing.T) {
	app := webuitest.New(t)
	e := started(app)
	e.bills = []recurring.Draft{{ID: "rent", Name: "Rent", Amount: money.New(90000, "USD"), Cadence: "monthly", NextDue: app.Today().AddDate(0, 0, -4)}}
	s := open(t, app, e, "/setup?view=bills")
	s.WaitFor("the bill", has(s, "You have added 1 bill. Rent was due Mar 14: $900."))
}
