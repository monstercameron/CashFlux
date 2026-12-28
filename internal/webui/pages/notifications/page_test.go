// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package notifications_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/notifications"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func usd(minor int64) money.Money { return money.New(minor, "USD") }

// household has rent due today, an account that runs low, a big payment and a to-do.
func household(t *testing.T) (*webuitest.App, notifications.API) {
	t.Helper()
	app := webuitest.New(t)
	today := app.Today()
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(5000), BalanceAsOf: today},
		domain.Account{ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(2000000), BalanceAsOf: today})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "sofa", AccountID: "savings", Payee: "Sofas", Date: today.AddDate(0, 0, -2), Amount: usd(-60000)})
	kerneltest.Seed(t, app.Fixture, kernel.Recurring,
		domain.Recurring{ID: "rent", Label: "Rent", AccountID: "savings", Amount: usd(-90000), Cadence: domain.CadenceMonthly, NextDue: today})
	kerneltest.Seed(t, app.Fixture, kernel.Tasks,
		domain.Task{ID: "call", Title: "Call the bank", Status: domain.StatusOpen, Due: today.AddDate(0, 0, 1), ReminderLeadDays: 2, MemberID: "ana"})
	return app, notifications.New(app.Kernel)
}

func open(t *testing.T, app *webuitest.App, api notifications.API, address string) *webuitest.Screen {
	t.Helper()
	// Routines check for alerts before the page opens; the page itself only reads them.
	if _, err := api.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	return app.Open(t, "/notifications", address, page.Page(api), page.Copy)
}

type spyAPI struct {
	notifications.API
	checks atomic.Int64
	visits atomic.Int64
}

func (s *spyAPI) Check(ctx context.Context) (notifications.Raised, error) {
	s.checks.Add(1)
	return s.API.Check(ctx)
}

func (s *spyAPI) Visit(ctx context.Context, wins ...string) (kernel.Receipt, error) {
	s.visits.Add(1)
	return s.API.Visit(ctx, wins...)
}

func TestOpeningNotificationsWritesNothing(t *testing.T) {
	app, api := household(t)
	spy := &spyAPI{API: api}
	s := app.Open(t, "/notifications", "/notifications", page.Page(spy), page.Copy)
	s.WaitFor("the empty page", has(s, "Nothing needs you right now."))
	if got := spy.checks.Load(); got != 0 {
		t.Errorf("Check called %d times on mount, want 0", got)
	}
	if got := spy.visits.Load(); got != 0 {
		t.Errorf("Visit called %d times on mount without Runtime.Visit, want 0", got)
	}
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

// pageMenu opens the menu beside the title.
func pageMenu(s *webuitest.Screen) { s.User.Click(s.QueryAll(`header [aria-haspopup="menu"]`)[0]) }

func leadsTo(t *testing.T, s *webuitest.Screen, name, want string) {
	t.Helper()
	if href, _ := s.Find("link", name).Attr("href"); href != want {
		t.Errorf("%q leads to %q, want %q", name, href, want)
	}
}

func TestAnswerAndButtons(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/notifications")
	s.WaitFor("the answer", has(s, "1 thing needs you now."))
	s.WaitFor("the rest of it", has(s, "more are worth a look."))
	s.WaitFor("whose to-do it is", has(s, "For Ana"))
	leadsTo(t, s, "Record payment: Pay Rent", "/recurring?pay=recurring%3Arent&due="+app.Today().Format("2006-01-02"))
	leadsTo(t, s, "Move money: Checking is running low", "/accounts?open=transfer&to=checking")
	leadsTo(t, s, "See transaction: Large payment to Sofas", "/transactions?open=sofa")
	leadsTo(t, s, "Open to-do: To-do: Call the bank", "/todo?open=call")
	if s.Title() != "Notifications" {
		t.Errorf("title %q", s.Title())
	}
}

func TestOneMember(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/notifications?member=ben")
	s.WaitFor("what is for everyone", has(s, "Pay Rent"))
	if strings.Contains(s.Text(), "Call the bank") {
		t.Error("Ben sees what is for Ana")
	}
	pageMenu(s)
	s.Press("menuitem", "Dismiss all")
	s.WaitFor("nothing for Ben", has(s, "No alerts for Ben"))
	s.Press("link", "Show everyone")
	s.WaitFor("what is for Ana", has(s, "Call the bank"))
}

func TestVisitEmptiesTheBell(t *testing.T) {
	app, api := household(t)
	app.Visit = func(ctx context.Context, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error) {
		return do(ctx)
	}
	if _, err := api.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if bell, err := api.Bell(t.Context()); err != nil || bell.New == 0 {
		t.Fatalf("%v, %d new before the visit", err, bell.New)
	}
	s := open(t, app, api, "/notifications")
	s.WaitFor("the bell to be empty", func() bool { bell, err := api.Bell(t.Context()); return err == nil && bell.New == 0 })
}

func TestRemindMeLater(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/notifications")
	s.Press("button", "More for Pay Rent")
	s.Press("menuitem", "In a week")
	s.WaitFor("the message", has(s, "Hidden for a week"))
	s.WaitFor("the alert to go", lacks(s, "Pay Rent"))
	s.Press("button", "Undo")
	s.WaitFor("the alert to return", has(s, "Pay Rent"))
}

func TestDismiss(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/notifications")
	s.Press("button", "More for Pay Rent")
	s.Press("menuitem", "Dismiss")
	s.WaitFor("the message", has(s, "Alert dismissed"))
	s.WaitFor("the new answer", has(s, "Nothing is urgent."))
	pageMenu(s)
	s.Press("menuitem", "Dismiss all")
	s.WaitFor("the next message", has(s, "Alerts dismissed"))
	s.WaitFor("the empty page", has(s, "Alerts appear here"))
	s.Press("button", "Undo")
	s.WaitFor("the alerts to return", has(s, "See transaction"))
	s.WaitFor("only those", lacks(s, "Pay Rent"))
}

func TestOneAlert(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/notifications")
	s.Press("link", "Checking is running low")
	s.WaitFor("the reason", has(s, "Why you see this"))
	s.WaitFor("the day", has(s, "Noticed"))
	dialog := func() bool { return len(s.QueryAll(`[role="dialog"]`)) > 0 }
	if !dialog() {
		t.Error("no drawer")
	}
	s.Press("button", "Dismiss")
	s.WaitFor("the drawer to close", func() bool { return !dialog() })
	s.WaitFor("the alert to go", lacks(s, "Checking is running low"))
}

func TestSettledAlert(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/notifications?open=nothing")
	s.WaitFor("the explanation", has(s, "This alert is settled"))
	leadsTo(t, s, "Open history", "/notifications?view=history")
}

func TestSeveralOfAKind(t *testing.T) {
	app, api := household(t)
	for _, id := range []string{"one", "two", "three"} {
		kerneltest.Seed(t, app.Fixture, kernel.Transactions,
			domain.Transaction{ID: id, AccountID: "savings", Payee: "Shop " + id, Date: app.Today(), Amount: usd(-70000)})
	}
	s := open(t, app, api, "/notifications")
	s.WaitFor("one row for all", has(s, "4 transactions to look at"))
	s.Press("button", "Show them: 4 transactions to look at")
	s.WaitFor("the shops", has(s, "Shop two"))
	if links := s.QueryAll(`[role="dialog"] a[href="/transactions?open=two"]`); len(links) != 1 {
		t.Errorf("%d links to the second transaction", len(links))
	}
}

func TestALongPileIsShortened(t *testing.T) {
	app, api := household(t)
	for i := range 40 {
		id := fmt.Sprintf("bill%02d", i)
		kerneltest.Seed(t, app.Fixture, kernel.Recurring,
			domain.Recurring{ID: id, Label: "Bill " + id, AccountID: "savings", Amount: usd(-1000), Cadence: domain.CadenceMonthly, NextDue: app.Today()})
	}
	s := open(t, app, api, "/notifications")
	s.WaitFor("the answer to count all of them", has(s, "41 things need you now."))
	s.WaitFor("the others to be counted", has(s, "Show 35 more"))
	s.WaitFor("what is worth a look to stay in sight", has(s, "Checking is running low"))
	s.Press("button", "Show 35 more")
	s.WaitFor("all of them", func() bool { return len(s.QueryAll(`[data-group="critical"] li`)) == 41 })
}

func TestHistory(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/notifications?view=history")
	s.WaitFor("the past alerts", has(s, "Pay Rent"))
	// It is late in the evening west of UTC, where a new day has begun.
	s.WaitFor("the day they were noticed", has(s, "today"))
	if strings.Contains(s.Text(), "tomorrow") {
		t.Error("an alert was noticed tomorrow")
	}
	s.Fill("Search past alerts", "checking")
	s.WaitFor("only what matches", lacks(s, "Pay Rent"))
	s.WaitFor("the match", has(s, "Checking is running low"))
	s.Fill("Search past alerts", "zebra")
	s.WaitFor("nothing", has(s, "No past alert matches"))
	s.Press("link", "Clear filters")
	s.WaitFor("all of them", has(s, "Pay Rent"))
	pageMenu(s)
	s.Press("menuitem", "Clear history")
	s.WaitFor("the message", has(s, "History cleared"))
	s.WaitFor("no history", has(s, "No past alerts yet"))
	s.Press("button", "Undo")
	s.WaitFor("the history to return", has(s, "Pay Rent"))
}

func TestNothingToSay(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, notifications.New(app.Kernel), "/notifications")
	s.WaitFor("the answer", has(s, "Nothing needs you right now."))
}

func TestViewersSortThroughThemToo(t *testing.T) {
	app, api := household(t)
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/notifications")
	s.WaitFor("the way to the bill", func() bool { return len(s.QueryAll(`a[href="/recurring?open=recurring%3Arent"]`)) == 1 })
	if strings.Contains(s.Text(), "Record payment") || strings.Contains(s.Text(), "Move money") {
		t.Error("a viewer is offered what only others may do")
	}
	s.Press("button", "More for Pay Rent")
	s.Press("menuitem", "Dismiss")
	s.WaitFor("the message", has(s, "Alert dismissed"))
}

func TestCompleteTaskAndCrossLinks(t *testing.T) {
	app, api := household(t)
	taskAPI := tasks.New(app.Kernel)
	if _, err := api.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	s := app.Open(t, "/notifications", "/notifications", page.New(api, taskAPI), page.Copy)
	s.WaitFor("done button", has(s, "Call the bank"))
	s.Press("button", "Done: To-do: Call the bank")
	s.WaitFor("toast", has(s, "To-do done"))
	if all := kerneltest.All(t, app.Fixture, kernel.Tasks); len(all) != 1 || all[0].Status != domain.StatusDone {
		t.Fatalf("tasks = %+v, want done", all)
	}
	s.Press("button", "Undo")
	s.WaitFor("reopened", func() bool {
		all := kerneltest.All(t, app.Fixture, kernel.Tasks)
		return len(all) == 1 && all[0].Status == domain.StatusOpen
	})

	// Viewer must not see the Done button.
	app.Identity.Become(domain.RoleViewer)
	vs := app.Open(t, "/notifications", "/notifications", page.New(api, taskAPI), page.Copy)
	vs.WaitFor("alert", has(vs, "Call the bank"))
	if strings.Contains(vs.Text(), "Done: To-do:") {
		t.Error("viewer offered Done button on notification")
	}

	// Verify backup, report range, and win specific links.
	from := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	app.Identity.Become(domain.RoleOwner)
	ws := app.Open(t, "/notifications", "/notifications", page.New(customAPI{
		API: api,
		alerts: []notifications.Alert{
			{ID: "bk", Kind: notifications.BackupDue, Severity: notifications.Warning, Title: notifications.Text{Key: "bk"}, Link: "/settings"},
			{ID: "rp", Kind: notifications.Summary, Severity: notifications.Info, Title: notifications.Text{Key: "rp"}, Link: "/reports", About: notifications.About{From: from, To: to}},
		},
		wins: []notifications.Win{
			{Key: "g", Kind: notifications.GoalReached, GoalID: "japan", Name: "Japan"},
			{Key: "b", Kind: notifications.BudgetsKept, Month: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), Count: 2},
		},
	}, taskAPI), page.Copy)
	ws.WaitFor("links", func() bool {
		return len(ws.QueryAll(`a[href="/settings?view=data&open=backup"]`)) == 1 &&
			len(ws.QueryAll(`a[href="/reports?from=2026-03-09&to=2026-03-15"]`)) == 1 &&
			len(ws.QueryAll(`a[href="/goals?open=japan"]`)) == 1 &&
			len(ws.QueryAll(`a[href="/budgets?month=2026-02"]`)) == 1
	})
}

type customAPI struct {
	notifications.API
	alerts []notifications.Alert
	wins   []notifications.Win
}

func (c customAPI) Page(_ context.Context, lens notifications.Lens) (notifications.Page, error) {
	var out notifications.Page
	for _, a := range c.alerts {
		if lens.Tab == notifications.Watching && a.Severity == notifications.Info {
			out.Entries = append(out.Entries, notifications.Entry{Alerts: []notifications.Alert{a}})
			out.Shown++
		} else if lens.Tab == notifications.NeedsYou && a.Severity == lens.Severity {
			out.Entries = append(out.Entries, notifications.Entry{Alerts: []notifications.Alert{a}})
			out.Shown++
		}
	}
	return out, nil
}

func (c customAPI) Wins(context.Context) ([]notifications.Win, error) { return c.wins, nil }

// TestOpeningInsideActiveTabPanel pins R7-13-2: Now / History tabs sit above the opening answer so
// opening the page or switching tabs never shifts the tab strip.
func TestOpeningInsideActiveTabPanel(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/notifications")
	s.WaitFor("the answer", has(s, "1 thing needs you now."))
	if len(s.QueryAll(`[role="tablist"]`)) != 1 {
		t.Fatalf("expected 1 tablist, got %d", len(s.QueryAll(`[role="tablist"]`)))
	}
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 {
		t.Fatal("expected notifications opening answer inside active tabpanel")
	}
}

func TestAlertDrawerMarksRecordView(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/notifications")
	s.WaitFor("the answer", has(s, "1 thing needs you now."))
	s.Press("link", "Pay Rent")
	s.WaitFor("alert drawer", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 1 })
	if len(s.QueryAll(`[role="dialog"] [data-record]`)) != 1 {
		t.Fatal("alert drawer missing [data-record]; startInForm skips the alert text and focuses the bottom action button")
	}
}

func TestDebtBillAlertLinksToTransferForm(t *testing.T) {
	app, api := household(t)
	today := app.Today()
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "acct-familyloan", Name: "Loan from Priya's parents", Type: domain.TypeLoan, Class: domain.ClassLiability,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD",
		OpeningBalance: usd(-5000_00), MinPayment: usd(200_00), DueDayOfMonth: today.Day(),
	})
	s := open(t, app, api, "/notifications")
	s.WaitFor("loan due alert", has(s, "Pay Loan from Priya's parents"))
	leadsTo(t, s, "Move money: Pay Loan from Priya's parents", "/accounts?open=transfer&to=acct-familyloan&amount=200.00")
}

// The button moves what is missing: into the account that cannot pay, and to the card that is over its limit.
func TestAccountsThatLackMoneyGetIt(t *testing.T) {
	app, api := household(t)
	today := app.Today()
	kerneltest.Seed(t, app.Fixture, kernel.Recurring,
		domain.Recurring{ID: "gas", Label: "Gas", AccountID: "checking", Amount: usd(-80_00), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 3)})
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "visa", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: usd(-525_00), CreditLimit: usd(500_00), BalanceAsOf: today})
	s := open(t, app, api, "/notifications")
	s.WaitFor("the shortage", has(s, "Not enough for what has to be paid in 3 days"))
	leadsTo(t, s, "Move money: Checking may be short by $30.00", "/accounts?open=transfer&to=checking&amount=30.00")
	leadsTo(t, s, "Move money: Visa is $25.00 over its limit", "/accounts?open=transfer&to=visa&amount=25.00")
	if strings.Contains(s.Text(), "running low") {
		t.Error("Checking is said to run low as well")
	}
}

// TestAMissingRateIsAdded pins that the alert about a currency without an exchange rate offers to add it.
func TestAMissingRateIsAdded(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "madrid", Name: "Madrid", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "EUR", OpeningBalance: money.New(500000, "EUR"), BalanceAsOf: app.Today()})
	s := open(t, app, api, "/notifications")
	s.WaitFor("the button", has(s, "Add rate"))
	if got := len(s.QueryAll(`a[href="/settings?view=currencies"]`)); got != 1 {
		t.Errorf("%d buttons lead to the rates, want 1", got)
	}
}
