// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func march(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }

// household has a few real records of March 2026.
func household(t testing.TB) *webuitest.App {
	t.Helper()
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)},
		domain.Account{ID: "savings", Name: "Rainy Day", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(500_00)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "shop", AccountID: "checking", Date: march(10), Payee: "Corner Market", Desc: "Corner Market", Amount: usd(-40_00), CategoryID: "food"},
		domain.Transaction{ID: "paint", AccountID: "checking", Date: march(12), Payee: "Paint Barn", Desc: "Paint Barn", Amount: usd(-25_50)},
		domain.Transaction{ID: "wage", AccountID: "checking", Date: march(13), Payee: "Employer", Desc: "Employer", Amount: usd(2_000_00), CategoryID: "pay"})
	return app
}

func real(t *testing.T, app *webuitest.App, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/transactions", address, page.Page(transactions.New(app.Kernel)), page.Copy)
}

// choose picks from a field that offers a list while somebody types.
func choose(s *webuitest.Screen, field, name string) {
	// The field is drawn anew when its choices arrive, which closes a list that was open before.
	s.WaitFor("the choices", func() bool {
		if len(s.QueryAll(`[role="option"]`)) > 0 {
			return true
		}
		s.User.Press(s.Field(field), "ArrowDown")
		return false
	})
	s.Fill(field, name)
	s.Press("option", name)
}

func stored(t *testing.T, app *webuitest.App, id string) domain.Transaction {
	t.Helper()
	for _, one := range kerneltest.All(t, app.Fixture, kernel.Transactions) {
		if one.ID == id {
			return one
		}
	}
	t.Fatalf("no transaction %q", id)
	return domain.Transaction{}
}

func TestOnRealRecords(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions")
	s.WaitFor("the answer and the list", has(s, "you spent $65.50 and $2,000 came in", "Corner Market", "Paint Barn", "Employer"))
	s = real(t, app, "/transactions?category=food")
	s.WaitFor("the one that matches", has(s, "Corner Market"))
	s.WaitFor("nothing else", without(s, "Paint Barn"))
	s = real(t, app, "/transactions?view=calendar")
	s.WaitFor("the calendar", func() bool { return len(s.QueryAll("table")) > 0 })
}

// Without an account no transaction can be saved, so the page and the forms ask for one first.
func TestWithoutAnAccount(t *testing.T) {
	app := webuitest.New(t)
	for _, address := range []string{"/transactions", "/transactions?open=new", "/transactions?open=line"} {
		s := real(t, app, address)
		s.WaitFor("the way to an account at "+address, has(s, "Add an account first"))
		where := ""
		if address != "/transactions" {
			where = "[role=dialog] "
		}
		s.WaitFor("its link at "+address, func() bool { return len(s.QueryAll(where+`a[href="/setup"]`)) == 1 })
		if len(s.QueryAll("form")) > 0 || strings.Contains(s.Text(), "Moved between your own accounts?") {
			t.Errorf("%s has a form that nobody can save", address)
		}
	}
	s := real(t, app, "/transactions")
	s.WaitFor("the page", has(s, "Add an account first"))
	if month := app.Kernel.Today().Format("January 2006"); strings.Contains(s.Text(), month) {
		t.Errorf("the page offers other months than %s", month)
	}
}

// The line is saved nowhere when the form takes it over, so Escape must not lose it without a question.
// Nobody answers the question here, and the form stays.
func TestTheFormKeepsTheLineItWasOpenedWith(t *testing.T) {
	s := real(t, household(t), "/transactions?open=line")
	s.User.Type(s.Find("textbox", "What did you pay?"), "42 Corner Market yesterday")
	press(t, s, "More details")
	s.WaitFor("the form", has(s, "Which way?"))
	if got := s.Field("Amount").Value(); got != "42.00" {
		t.Errorf("the form starts with %q", got)
	}
	s.User.Press(s.Field("Amount"), "Escape")
	s.Flush()
	if !has(s, "Which way?")() {
		t.Fatal("Escape closed the form and lost the line")
	}
}

// Money can move between two accounts, not within one.
func TestWithOneAccount(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(1_000_00)})
	s := real(t, app, "/transactions?open=new")
	s.Field("Amount")
	if !strings.Contains(s.Text(), "Add what you paid last") || strings.Contains(s.Text(), "Moved between your own accounts?") {
		t.Errorf("the page says %s", s.Text())
	}
	if len(s.QueryAll(`a[href="/setup?view=categories"]`)) != 1 {
		t.Error("a payment needs a category, there is none, and nothing leads to the set")
	}
}

func TestTheKeyThatAdds(t *testing.T) {
	s := real(t, household(t), "/transactions")
	s.WaitFor("the list", has(s, "Corner Market"))
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: design.KeyAdd})
	s.Field("Amount")
}

func TestAddOnRealRecords(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions?open=new")
	s.WaitFor("the form", func() bool { return len(s.QueryAll("[role=dialog] input")) > 1 })
	s.Fill("Amount", "12.34")
	s.Fill("Where", "Tea House")
	press(t, s, "Add transaction")
	s.WaitFor("the question for a category", func() bool { return len(s.QueryAll("[aria-invalid=true]")) == 1 })
	if n := len(kerneltest.All(t, app.Fixture, kernel.Transactions)); n != 3 {
		t.Fatalf("%d transactions, one was saved without a category", n)
	}
	choose(s, "Category", "Groceries")
	press(t, s, "Add transaction")
	s.WaitFor("the message", has(s, "Transaction added"))
	all := kerneltest.All(t, app.Fixture, kernel.Transactions)
	if len(all) != 4 {
		t.Fatalf("%d transactions", len(all))
	}
	for _, one := range all {
		if one.Payee == "Tea House" && one.Amount != usd(-12_34) {
			t.Errorf("stored %+v", one)
		}
	}
	s.Press("button", "Undo")
	s.WaitFor("it to go again", without(s, "Tea House"))
}

func TestDeleteOnRealRecords(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions")
	s.WaitFor("the list", has(s, "Corner Market"))
	s.Press("button", "More for Corner Market")
	s.Press("menuitem", "Delete")
	s.WaitFor("the new answer", has(s, "you spent $25.50"))
	s.Press("button", "Undo")
	s.WaitFor("the old answer", has(s, "you spent $65.50"))
	stored(t, app, "shop")
}

func TestReadOnRealRecords(t *testing.T) {
	app := household(t)
	for _, address := range []string{"open=shop", "edit=shop", "categorize=paint", "split=shop", "transfer=shop", "link=shop", "review=waiting", "open=templates", "open=filters", "by=shop", "months=all"} {
		t.Run(address, func(t *testing.T) {
			s := real(t, app, "/transactions?"+address)
			s.WaitFor("the page", func() bool { return len(s.QueryAll("h1")) > 0 && has(s, "$")() })
			if n := len(s.QueryAll("[role=alert]")); n > 0 {
				t.Errorf("%d alerts: %s", n, s.Text())
			}
		})
	}
}

func TestFileOnRealRecords(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions?categorize=paint")
	s.WaitFor("the payment", has(s, "Paint Barn"))
	choose(s, "Category", "Home")
	press(t, s, "Save category")
	s.WaitFor("the message", has(s, "Category saved"))
	if got := stored(t, app, "paint").CategoryID; got != "home" {
		t.Errorf("filed under %q", got)
	}
}

func TestEditOnRealRecords(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions?edit=shop")
	s.WaitFor("the form", has(s, "Edit transaction"))
	s.Fill("Amount", "44")
	press(t, s, "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))
	if got := stored(t, app, "shop"); got.Amount != usd(-44_00) || got.CategoryID != "food" {
		t.Errorf("stored %+v", got)
	}
}

func TestChangeSeveralOnRealRecords(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions")
	s.WaitFor("the list", has(s, "Corner Market"))
	s.Press("button", "Select")
	s.Press("button", "Select all 3")
	s.Press("button", "Change")
	s.WaitFor("the form", has(s, "Change 3 transactions"))
	s.Press("radio", "Yes")
	press(t, s, "Save changes")
	s.WaitFor("the message", has(s, "3 transactions changed"))
	if !stored(t, app, "wage").Cleared {
		t.Error("not cleared")
	}
}

func TestTransferOnRealRecords(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions?transfer=paint")
	s.WaitFor("the question", has(s, "Where did it go?"))
	s.Press("radio", "Rainy Day")
	press(t, s, "Make it a transfer")
	s.WaitFor("the message", has(s, "Made a transfer"))
	if got := stored(t, app, "paint"); got.TransferAccountID != "savings" {
		t.Errorf("stored %+v", got)
	}
}

func TestSingleAccountCannotTransferShowsEmptyState(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD"},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "kroger", AccountID: "checking", Date: march(10), Payee: "Kroger", Amount: usd(-45_20), CategoryID: "food"},
	)
	s := real(t, app, "/transactions?transfer=kroger")
	s.WaitFor("empty transfer state", has(s, "Add another account first", "Add account"))
}

// Report R7-S8 L-5: submitting Make it a transfer without choosing an account
// must attach the error to the Account field and say "Choose an account."
func TestTransferWithoutAccountHighlightsFieldWithPlainError(t *testing.T) {
	app := household(t)
	s := real(t, app, "/transactions?transfer=paint")
	s.WaitFor("the question", has(s, "Where did it go?"))
	press(t, s, "Make it a transfer")
	s.WaitFor("plain account error", has(s, "Fields to fix: 1", "Choose an account."))
	if strings.Contains(s.Text(), "that is in use") {
		t.Errorf("error still says 'that is in use': %s", s.Text())
	}
}
