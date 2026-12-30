// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func dateOf(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func TestReviewReturnsToPreviousMonthAndAccount(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "card", Name: "Demo Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD"},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "oct-1", AccountID: "card", Date: dateOf(2026, time.October, 10), Payee: "Maple Market", Desc: "Maple Market", Amount: money.New(-40_00, "USD")},
		domain.Transaction{ID: "oct-2", AccountID: "card", Date: dateOf(2026, time.October, 12), Payee: "Pine Cafe", Desc: "Pine Cafe", Amount: money.New(-20_00, "USD"), CategoryID: "food", Reviewed: true},
	)

	s := real(t, app, "/transactions?month=2026-10&account=card")
	s.WaitFor("october card list", has(s, "October 2026", "Maple Market", "Pine Cafe"))
	s.Press("button", "Review")
	s.WaitFor("review with Back to October", has(s, "Back to October", "Maple Market"))

	s.Press("button", "Back to October")
	s.WaitFor("back on october card view", func() bool {
		return s.Router().PeekQuery("review") == "" &&
			s.Router().PeekQuery("month") == "2026-10" &&
			s.Router().PeekQuery("account") == "card" &&
			has(s, "October 2026", "Pine Cafe")()
	})
}

func TestReviewDirectLinkFallsBackToAllTransactions(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "wait-1", AccountID: "checking", Date: march(10), Payee: "River Shop", Desc: "River Shop", Amount: money.New(-30_00, "USD")},
	)

	s := real(t, app, "/transactions?review=waiting")
	s.WaitFor("direct review link", has(s, "Show all transactions", "River Shop"))
	s.Press("button", "Show all transactions")
	s.WaitFor("left review", func() bool {
		return s.Router().PeekQuery("review") == "" && s.Router().PeekQuery("months") == "" && has(s, "River Shop")()
	})
}

func TestReviewReturnToPreviousViewWhenAllItemsFiled(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(1_000_00, "USD")},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "oct-wait", AccountID: "checking", Date: dateOf(2026, time.October, 15), Payee: "North Bakery", Desc: "North Bakery", Amount: money.New(-10_00, "USD")},
	)

	s := real(t, app, "/transactions?month=2026-10")
	s.WaitFor("october list", has(s, "October 2026", "North Bakery"))
	s.Press("button", "Review")
	s.WaitFor("one at a time", has(s, "One at a time", "Back to October"))
	s.Press("button", "One at a time")
	s.WaitFor("categorize drawer", has(s, "Save category"))
	choose(s, "Category", "Home")
	press(t, s, "Save category")
	s.WaitFor("everything filed with Back to October", has(s, "Everything is filed", "Back to October"))
	s.Press("button", "Back to October")
	s.WaitFor("returned to october", func() bool {
		return s.Router().PeekQuery("review") == "" && s.Router().PeekQuery("month") == "2026-10" && has(s, "October 2026", "North Bakery")()
	})
}

func TestOneAtATimeDefaultsSameOffAndShowsBulkScope(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "card", Name: "Demo Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD"},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "w1", AccountID: "checking", Date: march(10), Payee: "Corner Mart", Desc: "Corner Mart", Amount: money.New(-20_00, "USD")},
		domain.Transaction{ID: "w2", AccountID: "card", Date: dateOf(2026, time.February, 14), Payee: "Corner Mart", Desc: "Corner Mart", Amount: money.New(-30_00, "USD")},
		domain.Transaction{ID: "w3", AccountID: "checking", Date: dateOf(2026, time.January, 5), Payee: "Corner Mart", Desc: "Corner Mart", Amount: money.New(-50_00, "USD")},
	)

	// Leaving the switch off files only the current payment.
	s := real(t, app, "/transactions?review=waiting&categorize=w1")
	s.WaitFor("filing drawer", has(s, "Also the 2 others from Corner Mart without a category", "Save category"))
	sw := s.Find("switch", "Also the 2 others from Corner Mart without a category")
	if sw == nil {
		t.Fatal("missing switch for other unfiled transactions")
	}
	if checked, _ := sw.Attr("aria-checked"); checked == "true" {
		t.Fatalf("same-payee switch defaulted ON, want OFF")
	}
	// Summary names the other accounts and date span; disclosure lists individual rows.
	s.WaitFor("scope summary", func() bool {
		text := strings.ReplaceAll(dialogText(s), "\u00a0", " ")
		return strings.Contains(text, "Demo Card") && strings.Contains(text, "Everyday Checking") &&
			strings.Contains(text, "See the 2 other transactions")
	})
	s.Press("button", "See the 2 other transactions")
	s.WaitFor("disclosure rows", func() bool {
		text := strings.ReplaceAll(dialogText(s), "\u00a0", " ")
		return strings.Contains(text, "Feb 14") && strings.Contains(text, "Jan 5") &&
			strings.Contains(text, "$30") && strings.Contains(text, "$50")
	})
	choose(s, "Category", "Home")
	press(t, s, "Save category")
	s.WaitFor("single saved", func() bool { return stored(t, app, "w1").CategoryID == "home" })
	if stored(t, app, "w2").CategoryID != "" || stored(t, app, "w3").CategoryID != "" {
		t.Fatalf("other payments changed with switch OFF: w2=%q w3=%q", stored(t, app, "w2").CategoryID, stored(t, app, "w3").CategoryID)
	}

	// Toggling the switch ON updates the save button label with the exact count and files all remaining.
	s2 := real(t, app, "/transactions?review=waiting&categorize=w2")
	s2.WaitFor("second filing drawer", has(s2, "Also the other one from Corner Mart without a category", "Save category"))
	sw2 := s2.Find("switch", "Also the other one from Corner Mart without a category")
	if sw2 == nil {
		t.Fatal("missing switch on second drawer")
	}
	s2.User.Click(sw2)
	s2.WaitFor("bulk save label", has(s2, "Save category for 2 transactions"))
	choose(s2, "Category", "Groceries")
	press(t, s2, "Save category for 2 transactions")
	s2.WaitFor("both saved", func() bool {
		return stored(t, app, "w2").CategoryID == "food" && stored(t, app, "w3").CategoryID == "food"
	})
}

func TestCustomDateRangeFilterPreservesFiltersAndResetsPage(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "alex", Name: "Alex"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "d-jan", AccountID: "checking", MemberID: "alex", CategoryID: "food", Date: dateOf(2026, time.January, 15), Payee: "Jan Store", Desc: "Jan Store", Amount: money.New(-10_00, "USD"), Reviewed: true},
		domain.Transaction{ID: "d-feb", AccountID: "checking", MemberID: "alex", CategoryID: "food", Date: dateOf(2026, time.February, 10), Payee: "Feb Store", Desc: "Feb Store", Amount: money.New(-20_00, "USD"), Reviewed: true},
		domain.Transaction{ID: "d-mar", AccountID: "checking", MemberID: "alex", CategoryID: "food", Date: dateOf(2026, time.March, 5), Payee: "Mar Store", Desc: "Mar Store", Amount: money.New(-30_00, "USD"), Reviewed: true},
		domain.Transaction{ID: "d-other", AccountID: "savings", MemberID: "alex", CategoryID: "food", Date: dateOf(2026, time.February, 11), Payee: "Other Acct", Desc: "Other Acct", Amount: money.New(-40_00, "USD"), Reviewed: true},
	)

	s := real(t, app, "/transactions?account=checking&member=alex&page=2&open=filters")
	s.WaitFor("filter drawer", has(s, "Custom dates"))
	s.Field("Time").Change("custom")
	s.WaitFor("custom dates drawer", has(s, "From", "To"))
	if s.Router().PeekQuery("account") != "checking" || s.Router().PeekQuery("member") != "alex" {
		t.Fatalf("filters lost opening custom dates: account=%q member=%q", s.Router().PeekQuery("account"), s.Router().PeekQuery("member"))
	}

	// Out-of-order dates are refused.
	s.Fill("From", "2026-02-20")
	s.Fill("To", "2026-02-01")
	s.PressInDrawer("Show")
	s.WaitFor("date order error", has(s, "This is before the first day"))

	// Valid custom range applies, keeps account & member, and resets page.
	s.Fill("From", "2026-02-01")
	s.Fill("To", "2026-02-28")
	s.PressInDrawer("Show")
	s.WaitFor("february results", func() bool {
		return s.Router().PeekQuery("from") == "2026-02-01" &&
			s.Router().PeekQuery("to") == "2026-02-28" &&
			s.Router().PeekQuery("account") == "checking" &&
			s.Router().PeekQuery("member") == "alex" &&
			s.Router().PeekQuery("page") == "" &&
			has(s, "Feb Store", "Edit dates")() &&
			!strings.Contains(s.Text(), "Jan Store") &&
			!strings.Contains(s.Text(), "Mar Store") &&
			!strings.Contains(s.Text(), "Other Acct")
	})

	// Clicking "Edit dates" next to the scope chip reopens the custom range drawer pre-filled.
	s.Press("button", "Edit dates")
	s.WaitFor("reopened dates drawer", func() bool {
		return s.Field("From") != nil && s.Field("From").Value() == "2026-02-01" && s.Field("To").Value() == "2026-02-28"
	})
	s.Fill("From", "2026-01-01")
	s.Fill("To", "2026-01-31")
	s.PressInDrawer("Show")
	s.WaitFor("january results", func() bool {
		return s.Router().PeekQuery("from") == "2026-01-01" &&
			s.Router().PeekQuery("to") == "2026-01-31" &&
			s.Router().PeekQuery("account") == "checking" &&
			s.Router().PeekQuery("member") == "alex" &&
			has(s, "Jan Store")() &&
			!strings.Contains(s.Text(), "Feb Store")
	})
}
