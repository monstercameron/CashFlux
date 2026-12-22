// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// The household's day in every test is Wednesday, 18 March 2026.
func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func open(t *testing.T, app *webuitest.App) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/", "/", page.Page(dashboard.New(app.Kernel)), page.Copy)
}

// household has $2,562 in its account on 18 March, after a pay of $1,000 and $438 for groceries on
// a budget of $400.
func household(t *testing.T) *webuitest.App {
	t.Helper()
	app := webuitest.New(t)
	f := app.Fixture
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Everyday checking", Class: domain.ClassAsset,
		Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(200000), BalanceAsOf: on(3, 17)})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay", AccountID: "checking", Date: on(3, 1), Payee: "Acme", Amount: usd(100000)},
		domain.Transaction{ID: "shop", AccountID: "checking", Date: on(3, 17), Payee: "Trader Joe’s", Amount: usd(-43800), CategoryID: "food"})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "groceries", Name: "Groceries", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(40000)})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "power", Label: "Electricity", AccountID: "checking", Amount: usd(-9600), Cadence: domain.CadenceMonthly, NextDue: on(3, 19)})
	kerneltest.Seed(t, f, kernel.Tasks, domain.Task{ID: "insurer", Title: "Call the insurer", Status: domain.StatusOpen, Priority: domain.PriorityMedium, Due: on(3, 16)})
	return app
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func TestWhereThingsStand(t *testing.T) {
	s := open(t, household(t))
	for _, text := range []string{
		"In March, $1,000 has come in and $438 has gone out. Your net worth is $2,562.",
		"Coming up", "Electricity", "tomorrow", "$96.00",
		"Budgets", "109% used", "Trader Joe’s", "−$438.00", "Call the insurer", "was due Mar 16", "You own", "$2,562.00",
	} {
		s.WaitFor(text, has(s, text))
	}
	for name, want := range map[string]string{
		"Electricity": "/recurring?open=power", "Trader Joe’s": "/transactions?open=shop", "Groceries": "/budgets?open=groceries",
		"All to-dos": "/todo", "Add transaction": "/transactions?open=new",
	} {
		if href, _ := s.Find("link", name).Attr("href"); href != want {
			t.Errorf("%q leads to %q, not %q", name, href, want)
		}
	}
}

func TestAMissingRate(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "swiss", Name: "Swiss savings", Class: domain.ClassAsset,
		Type: domain.TypeSavings, Currency: "CHF", OpeningBalance: money.New(50000, "CHF"), BalanceAsOf: on(3, 17)})
	s := open(t, app)
	s.WaitFor("the answer", has(s, "Your net worth is $2,562. That leaves out amounts in CHF, which have no exchange rate."))
}

func TestStart(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app)
	s.WaitFor("the welcome", has(s, "See where your money stands"))
	s.WaitFor("the steps", has(s, "Getting started"))
	s.Press("button", "Hide")
	s.WaitFor("the message", has(s, "Steps hidden"))
	s.WaitFor("the steps to go", func() bool { return !strings.Contains(s.Text(), "Getting started") })
	s.Press("button", "Undo")
	s.WaitFor("the steps to return", has(s, "Getting started"))

	app.Identity.Become(domain.RoleViewer)
	s = open(t, app)
	s.WaitFor("the welcome", has(s, "See where your money stands"))
	if text := s.Text(); strings.Contains(text, "Add your first account") || strings.Contains(text, "Getting started") {
		t.Errorf("a viewer is asked to add something:\n%s", text)
	}
}

func TestViewersOnlyLook(t *testing.T) {
	app := household(t)
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app)
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	if strings.Contains(s.Text(), "Add transaction") {
		t.Error("a viewer is offered to add a transaction")
	}
}
