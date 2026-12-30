// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/provisional"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func date(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

// household earns $4,200 a month and saves $250 of it. Food may cost $600 and is over in February,
// rent $1,200. Haircuts have no budget.
func household(t *testing.T) (*webuitest.App, budgets.API) {
	t.Helper()
	app := webuitest.New(t)
	f := app.Fixture
	category := func(id, name string, kind domain.CategoryKind, class domain.CategoryClass) domain.Category {
		return domain.Category{ID: id, Name: name, Kind: kind, CategoryClass: class}
	}
	kerneltest.Seed(t, f, kernel.Categories,
		category("food", "Food", domain.KindExpense, domain.ClassFlex), category("home", "Rent", domain.KindExpense, domain.ClassFixed),
		category("car", "Car", domain.KindExpense, domain.ClassNonMonthly), category("hair", "Haircuts", domain.KindExpense, domain.ClassFlex),
		category("salary", "Salary", domain.KindIncome, ""))
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "savings", Name: "Rainy day", Type: domain.TypeSavings, Currency: "USD", OwnerID: budgets.Shared, MonthlySavings: usd(25000)})
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{ID: "fund", Name: "Emergency fund", OwnerID: budgets.Shared, AccountID: "savings", TargetAmount: usd(500000), CurrentAmount: usd(0)})
	budget := func(id, name, category string, limit int64) domain.Budget {
		return domain.Budget{ID: id, Name: name, CategoryID: category, OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(limit)}
	}
	kerneltest.Seed(t, f, kernel.Budgets, budget("food", "Food", "food", 60000), budget("home", "Rent", "home", 120000))
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", CategoryID: "home", AccountID: "checking", Amount: usd(-120000), Cadence: domain.CadenceMonthly, NextDue: date(time.March, 1)})
	for i, food := range []int64{31000, 63800, 17200} {
		month := time.Month(i + 1)
		pay := func(id, category string, day int, amount int64) domain.Transaction {
			return domain.Transaction{ID: fmt.Sprint(id, i), Date: date(month, day), CategoryID: category, AccountID: "checking", Amount: usd(amount)}
		}
		kerneltest.Seed(t, f, kernel.Transactions, pay("pay", "salary", 2, 420000), pay("rent", "home", 1, -120000), pay("food", "food", 5, -food),
			pay("hair", "hair", 9, -4500), pay("odd", "", 10, -1234), pay("fuel", "car", 11, -5000))
		// Bills links the rent as soon as it is paid, and Budgets asks it what is open. Bills is not here.
		kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("rent", date(month, 1), fmt.Sprint("rent", i), kerneltest.Now))
	}
	return app, budgets.New(app.Kernel)
}

func open(t *testing.T, app *webuitest.App, api budgets.API, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/budgets", address, page.Page(api), page.Copy)
}

func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		for _, text := range texts {
			if !strings.Contains(s.Text(), text) {
				return false
			}
		}
		return true
	}
}

func current(t *testing.T, api budgets.API) budgets.Page {
	t.Helper()
	p, err := api.Page(t.Context(), budgets.View{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBudgetsSayWhatIsLeft(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "trip", Name: "Holiday", CategoryID: "car", OwnerID: budgets.Shared, Period: domain.PeriodYearly, Limit: usd(100000), Direction: domain.DirectionSave})
	s := open(t, app, api, "/budgets")
	s.WaitFor("this month", has(s, "You have $428 left to spend until", "Every budget is on track", "$428.00 left", "$172.00 of $600.00", "Saving up", "Holiday", "a year"))
	if !strings.Contains(s.Text(), "All used") {
		t.Errorf("a paid rent needs no look: %s", s.Text())
	}
	s.Press("button", "Previous month")
	s.WaitFor("a month that is over", has(s, "February 2026 ended $38 over.", "Food ended $38 over.", "1 budget needs a look", "$638.00 of $600.00"))
	s = open(t, app, api, "/budgets?month=2026-05")
	s.WaitFor("a month ahead", has(s, "The plan for May 2026", "$600.00 planned"))
}

func TestWithoutBudgets(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, budgets.New(app.Kernel), "/budgets")
	s.WaitFor("what a budget is", has(s, "Decide where your money goes"))
	for _, early := range []string{"Set your expected income", "Year"} {
		if strings.Contains(s.Text(), early) {
			t.Errorf("%q says nothing to somebody without a budget: %s", early, s.Text())
		}
	}
	s = open(t, app, budgets.New(app.Kernel), "/budgets?month=2026-01")
	s.WaitFor("a way back from another month", has(s, "January 2026", "Year"))
}

func TestPlanComparesWithIncome(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets")
	s.WaitFor("the plan", has(s, "$2,150 of your income is not planned yet.", "Decide what gets it", "Your plan", "$1,800.00", "$250.00", "$4,200.00"))
	s.WaitFor("what no budget counts", has(s, "No budget counts this", "$107.34", "Haircuts", "Car", "Without a category"))
	// Report R7-specialist-9-5: "Sort them" carries the viewed month so Transactions opens the same month.
	if href, _ := s.Find("link", "Sort them").Attr("href"); href != "/transactions?category=none&month=2026-03" {
		t.Errorf("sorting leads to %q", href)
	}
	// It reads from what comes in to what is left of it.
	at := strings.Index(s.Text(), "Your plan")
	for _, name := range []string{"Income you count on", "Budgets", "Saving", "Not planned", "Come in so far"} {
		next := strings.Index(s.Text()[at:], name)
		if next < 0 {
			t.Fatalf("%q is missing or in the wrong place: %s", name, s.Text())
		}
		at += next + len(name)
	}
}

func TestUnbudgetedShowsFiveAndMore(t *testing.T) {
	app, api := household(t)
	for i := range 5 {
		id := fmt.Sprintf("extra-%d", i)
		name := fmt.Sprintf("Extra %d", i)
		kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: id, Name: name, Kind: domain.KindExpense, CategoryClass: domain.ClassFlex})
		spend(t, app.Fixture, "tx-"+id, id, "", int64((i+1)*100))
	}
	// Total unbudgeted categories: Car ($50), Haircuts ($45), Without a category ($12.34), Extra 4..0 ($5..$1) = 8 rows.
	s := open(t, app, api, "/budgets")
	s.WaitFor("five largest and more button", has(s, "No budget counts this", "$122.34", "Car", "Haircuts", "Show 3 more"))
	if strings.Contains(s.Text(), "Extra 0") {
		t.Errorf("smallest unbudgeted row should be hidden until expanded")
	}
	s.Press("button", "Show 3 more")
	s.WaitFor("all rows shown", has(s, "Extra 0", "Show fewer", "$122.34"))
}

func TestPlanOrderPhoneVsWide(t *testing.T) {
	app, api := household(t)
	build := page.Page(api)
	phone := open(t, app, api, "/budgets")
	phone.WaitFor("both sections", has(phone, "Your plan", "No budget counts this"))
	if strings.Index(phone.Text(), "Your plan") > strings.Index(phone.Text(), "No budget counts this") {
		t.Errorf("on phone, Your plan should appear before No budget counts this")
	}
	window := observers.NewMocks()
	window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", true)
	wide := app.Open(t, "/budgets", "/budgets", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	wide.WaitFor("both sections", has(wide, "Your plan", "No budget counts this"))
	if strings.Index(wide.Text(), "No budget counts this") > strings.Index(wide.Text(), "Your plan") {
		t.Errorf("on wide screen, No budget counts this should be main (before Your plan aside): %s", wide.Text())
	}
}

// A corrected balance is neither income nor spending, and the page says so with either method (#680).
func TestCorrectedBalancesAreNamed(t *testing.T) {
	app, api := household(t)
	none := open(t, app, api, "/budgets")
	none.WaitFor("this month", has(none, "Haircuts"))
	if strings.Contains(none.Text(), "Not counted") {
		t.Error("nothing was corrected, and the page says so")
	}
	down, _ := provisional.New("down", "checking", "", 9000, 5000, "USD", date(time.March, 12), kerneltest.Now)
	up, _ := provisional.New("up", "savings", "", 0, 1000, "USD", date(time.February, 12), kerneltest.Now)
	more, _ := provisional.New("more", "savings", "", 1000, 7000, "USD", date(time.February, 14), kerneltest.Now)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, down, up, more)
	s := open(t, app, api, "/budgets")
	s.WaitFor("this month", has(s, "Not counted", "1 corrected balance", "−$40.00", "$107.34"))
	s.Press("button", "Previous month")
	s.WaitFor("the month before", has(s, "Not counted", "2 corrected balances", "+$70.00"))

	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	s = open(t, app, api, "/budgets")
	s.WaitFor("the method with one amount", has(s, "Everyday spending", "Not counted", "1 corrected balance", "−$40.00"))
}

func TestAPlanOverTheIncomeSaysSo(t *testing.T) {
	app, api := household(t)
	if _, err := api.SetMonthlySavings(t.Context(), "savings", usd(300000)); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets")
	s.WaitFor("the excess", has(s, "The plan is $600 more than your income", "Over your income", "$600.00"))
	if strings.Contains(s.Text(), "Decide what gets it") {
		t.Error("there is nothing to give out")
	}
}

func TestSavingAccounts(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=saving")
	s.WaitFor("the goal behind the account", has(s, "You set aside $250 a month.", "For Emergency fund"))
	fillSaving(s, "Rainy day (USD)", "300")
	leaveSaving(s, "Rainy day (USD)")
	s.WaitFor("the message", has(s, "Rainy day gets $300 a month"))
	if got := current(t, api).Savings[0].Monthly; got != usd(30000) {
		t.Errorf("saved %v", got)
	}
	s.Press("button", "Undo")
	s.WaitFor("the amount to return", func() bool { return s.Find("textbox", "Rainy day (USD)").Value() == "250.00" })
	s.Press("button", "Use $250 for Emergency fund (Rainy day)")
	s.WaitFor("the goal", has(s, "Goal updated"))
	s.Press("button", "Share $2,150 equally")
	s.WaitFor("the share", func() bool { return s.Find("textbox", "Rainy day (USD)").Value() == "2,400.00" })
}

// slowPage holds back what the page reads until it is let go.
type slowPage struct {
	budgets.API
	gate *sync.RWMutex
}

func (a slowPage) Page(ctx context.Context, view budgets.View) (budgets.Page, error) {
	a.gate.RLock()
	defer a.gate.RUnlock()
	return a.API.Page(ctx, view)
}

func TestAQuickUndoShowsInTheField(t *testing.T) {
	app, api := household(t)
	slow := slowPage{api, new(sync.RWMutex)}
	s := open(t, app, slow, "/budgets?open=saving")
	s.WaitFor("the field", has(s, "Rainy day"))
	slow.gate.Lock()
	fillSaving(s, "Rainy day (USD)", "300")
	leaveSaving(s, "Rainy day (USD)")
	s.WaitFor("the message", has(s, "Rainy day gets $300 a month"))
	s.Press("button", "Undo")
	s.WaitFor("the amount to return", func() bool { return current(t, api).Savings[0].Monthly == usd(25000) })
	slow.gate.Unlock()
	s.WaitFor("the field to follow", func() bool { return s.Find("textbox", "Rainy day (USD)").Value() == "250.00" })
}

func TestSavingKeepsWhatWasRefused(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=saving")
	fillSaving(s, "Rainy day (USD)", "-5")
	leaveSaving(s, "Rainy day (USD)")
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	if got := s.Find("textbox", "Rainy day (USD)").Value(); got != "-5" {
		t.Errorf("the field lost what was typed: %q", got)
	}
	if got := current(t, api).Savings[0].Monthly; got != usd(25000) {
		t.Errorf("saved %v", got)
	}
}

func TestAnEmptySavingFieldSavesNothing(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/budgets?open=saving")
	fillSaving(s, "Rainy day (USD)", "")
	leaveSaving(s, "Rainy day (USD)")
	s.WaitFor("what to type", has(s, "Type an amount, such as 250.00"))
	if got := current(t, api).Savings[0].Monthly; got != usd(25000) {
		t.Errorf("saved %v", got)
	}
	fillSaving(s, "Rainy day (USD)", "0")
	leaveSaving(s, "Rainy day (USD)")
	s.WaitFor("no saving", func() bool { return current(t, api).Savings[0].Monthly.Amount == 0 })
}

// fillSaving and leaveSaving operate on an aria-labelled saving input.
func fillSaving(s *webuitest.Screen, label, text string) {
	field := s.Find("textbox", label)
	s.User.Clear(field)
	if text != "" {
		s.User.Type(field, text)
	}
	s.Flush()
}

func leaveSaving(s *webuitest.Screen, label string) {
	field := s.Find("textbox", label)
	field.Change(field.Value())
}

// leave tells a field that the person is done with it.
func leave(s *webuitest.Screen, label string) {
	field := s.Field(label)
	field.Change(field.Value())
}

func TestFlex(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "power", Name: "Electricity", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed})
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets?open=everyday")
	s.WaitFor("bills, and costs now and then", has(s, "Bills", "Rent", "Paid", "$1,200.00", "Electricity", "No bill expected", "Now and then", "Car", "Nothing set aside"))
	s.Fill("Amount", "500+12.50")
	s.Press("button", "Save amount")
	s.WaitFor("the message", has(s, "Everyday amount saved"))
	s.WaitFor("the drawer to close", closed(s))
	if got := current(t, api).Pool.Target; got != usd(51250) {
		t.Errorf("saved %v", got)
	}
	s.Press("button", "Undo")
	s.WaitFor("the amount to go", func() bool { return current(t, api).Pool.Target.IsZero() })
}

func TestAnEverydayAmountForOneMonth(t *testing.T) {
	app, api := household(t)
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetFlexAmount(t.Context(), budgets.FlexAmount{Amount: usd(50000), ForGood: true}); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets?open=everyday")
	s.WaitFor("the usual amount", func() bool { return s.Field("Amount").Value() == "500.00" })
	s.Press("radio", "Only March 2026")
	s.Fill("Amount", "650")
	s.Press("button", "Save amount")
	s.WaitFor("what is usual", has(s, "Only for March 2026, usually $500"))
	if pool := current(t, api).Pool; pool.Monthly != usd(65000) || pool.Usual != usd(50000) {
		t.Errorf("this month allows %v, others %v", pool.Monthly, pool.Usual)
	}
}

func closed(s *webuitest.Screen) func() bool {
	return func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 }
}

func TestViewersOnlyLook(t *testing.T) {
	app, api := household(t)
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/budgets?open=saving")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	s.WaitFor("the plan", has(s, "Income you count on"))
	if !closed(s)() {
		t.Error("a form opened")
	}
	for _, name := range []string{"Saving accounts", "Decide what gets it", "Make a budget"} {
		if strings.Contains(s.Text(), name) {
			t.Errorf("a viewer is offered %q", name)
		}
	}
}

func TestMissingRateIsNamed(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "swiss", Name: "Swiss savings", Type: domain.TypeSavings, Currency: "CHF", OwnerID: budgets.Shared, MonthlySavings: money.New(10000, "CHF")})
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "ski", Name: "Skiing", CategoryID: "car", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: money.New(5000, "CHF")})
	s := open(t, app, api, "/budgets")
	s.WaitFor("the budget without figures", has(s, "No figures", "Skiing", "Needs an exchange rate for CHF"))
	s.WaitFor("the currency", has(s, "$250.00", "Without CHF, which has no exchange rate"))
	for _, claim := range []string{"Not planned", "Over your income"} {
		if strings.Contains(s.Text(), claim) {
			t.Errorf("the page says %q without knowing it", claim)
		}
	}
	s.Press("button", "Saving accounts")
	s.WaitFor("each account in its own currency", func() bool { return s.Find("textbox", "Swiss savings (CHF)").Value() == "100.00" })
}

// R7B-6-9: unbudgeted category rows give each "Make a budget" button a distinct accessible name
// naming its category.
func TestUntrackedRowActionsHaveDistinctAccessibleNames(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "car-spend", Date: date(time.March, 6), CategoryID: "car", AccountID: "checking", Amount: usd(-4500)})
	s := open(t, app, api, "/budgets")
	s.WaitFor("untracked categories", has(s, "Haircuts", "Car"))
	seen := map[string]bool{}
	for _, el := range s.QueryAll("a, button") {
		if strings.TrimSpace(el.Text()) == "Make a budget" {
			label, _ := el.Attr("aria-label")
			if label == "" {
				t.Errorf("Make a budget control missing distinct aria-label")
			}
			seen[label] = true
		}
	}
	for _, want := range []string{"Make a budget: Haircuts", "Make a budget: Car"} {
		if !seen[want] {
			t.Errorf("missing accessible name %q among %v", want, seen)
		}
	}
}

// Typing 0 into a saving account that already saves $0 must not show a saved toast with Undo.
func TestSavingAccountZeroUnchangedShowsNoToast(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "roth", Name: "Roth IRA", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared})
	s := open(t, app, api, "/budgets?open=saving")
	s.WaitFor("roth field", func() bool { return s.Find("textbox", "Roth IRA (USD)").Exists() })
	field := s.Find("textbox", "Roth IRA (USD)")
	field.Input("0")
	s.User.Tab()
	s.Flush()
	if strings.Contains(s.Text(), "gets $0 a month") {
		t.Errorf("unchanged $0 saving showed a toast: %s", s.Text())
	}
}

// slow answers only once it may, and with err when that is set.
type slow struct {
	budgets.API
	gate chan struct{}
	err  error
}

func (s slow) Page(ctx context.Context, view budgets.View) (budgets.Page, error) {
	select {
	case <-s.gate:
	case <-ctx.Done():
		return budgets.Page{}, ctx.Err()
	}
	if s.err != nil {
		return budgets.Page{}, s.err
	}
	return s.API.Page(ctx, view)
}

// The months to step through stand below the answer of a wide page. They stay where they are when it
// comes, because its room is kept from the beginning.
func TestTheAnswerHasItsRoomBeforeItComes(t *testing.T) {
	app, api := household(t)
	gate := make(chan struct{})
	s := open(t, app, slow{API: api, gate: gate}, "/budgets")
	if got := len(s.QueryAll(`[data-pending="true"]`)); got != 1 {
		t.Errorf("%d answers keep their room while the page is read, want 1", got)
	}
	close(gate)
	s.WaitFor("the answer", has(s, "You have $428 left to spend until"))
	if got := len(s.QueryAll(`[data-pending="true"]`)); got != 0 {
		t.Errorf("%d answers still keep their room", got)
	}
}

// The room goes when no answer will come, or the reason would stand below a hole.
func TestAFailedPlanKeepsNoRoomForAnAnswer(t *testing.T) {
	app, api := household(t)
	gate := make(chan struct{})
	close(gate)
	s := open(t, app, slow{API: api, gate: gate, err: errors.New("disk")}, "/budgets")
	s.WaitFor("the reason", has(s, "Try again"))
	if got := len(s.QueryAll(`[data-pending="true"]`)); got != 0 {
		t.Errorf("%d answers still keep their room", got)
	}
	if got := len(s.QueryAll(`[data-answer]`)); got != 0 {
		t.Errorf("failed load rendered %d answer elements: %s", got, s.Text())
	}
}

// With one amount for everything there is no budget to add. The first steps, Help and the search all lead to the
// form for a new budget, and it is the everyday amount that opens there.
func TestAskingForABudgetOpensTheEverydayAmount(t *testing.T) {
	app, api := household(t)
	if _, err := api.SetMethod(t.Context(), budgets.Flex); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/budgets?open=new")
	s.WaitFor("the everyday amount", has(s, "Save amount", "Leave it empty to set no amount."))
	if strings.Contains(s.Text(), "Add budget") {
		t.Error("a budget is offered that would not count")
	}
	app.Identity.Become(domain.RoleViewer)
	s = open(t, app, api, "/budgets?open=new")
	s.WaitFor("the page", has(s, "Everyday spending"))
	if !closed(s)() {
		t.Error("a form opened for somebody who may only look")
	}
}
