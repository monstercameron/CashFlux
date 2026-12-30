// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
)

func TestViewTabsAboveCashChartAndOnlyOnComingUp(t *testing.T) {
	app := household(t, 2_380_00, bills()...)

	s := open(t, app, "/recurring")
	s.WaitFor("coming up loaded", has(s, "Lowest point:", "City Power"))
	if len(s.QueryAll(`[data-showpiece="cash"]`)) != 1 {
		t.Fatalf("expected cash chart on Coming up")
	}
	tabsPos := strings.Index(s.Text(), "Coming up")
	cashPos := strings.Index(s.Text(), "Lowest point:")
	if tabsPos < 0 || cashPos < 0 || tabsPos > cashPos {
		t.Fatalf("expected view tabs (pos %d) before cash chart (pos %d)", tabsPos, cashPos)
	}

	for _, addr := range []string{"/recurring?view=calendar", "/recurring?view=all"} {
		view := open(t, app, addr)
		view.WaitFor("view loaded", has(view, "Calendar", "All items"))
		if got := len(view.QueryAll(`[data-showpiece="cash"]`)); got != 0 {
			t.Fatalf("%s rendered %d cash charts, want 0", addr, got)
		}
	}
}

func TestCancelAndUncancelItemScopeByID(t *testing.T) {
	subA := item("sub-a", "Cloud Backup", -9_99, day(3, 20), func(r *domain.Recurring) { r.CategoryID = "subscriptions" })
	subB := item("sub-b", "Cloud Backup", -19_99, day(3, 25), func(r *domain.Recurring) { r.CategoryID = "subscriptions" })
	app := household(t, 2_380_00, subA, subB)

	s := open(t, app, "/recurring?open=sub-a")
	s.WaitFor("sub-a open", has(s, "Cloud Backup is $9.99 every month."))
	fromMenu(s, "I cancelled this")
	s.WaitFor("sub-a cancelled", has(s, "You cancelled it "))

	cancels := kerneltest.All(t, app.Fixture, kernel.Cancellations)
	if len(cancels) != 1 || cancels[0].ItemID != "sub-a" {
		t.Fatalf("expected only sub-a cancellation record, got %+v", cancels)
	}
	api := recurring.New(app.Kernel)
	if d, err := api.Item(t.Context(), "sub-a"); err != nil || d.CancelledOn.IsZero() {
		t.Fatalf("expected sub-a cancelled in Detail, got err=%v CancelledOn=%v", err, d.CancelledOn)
	}
	if d, err := api.Item(t.Context(), "sub-b"); err != nil || !d.CancelledOn.IsZero() {
		t.Fatalf("expected sub-b active in Detail, got err=%v CancelledOn=%v", err, d.CancelledOn)
	}

	fromMenu(s, "I still have it")
	s.WaitFor("sub-a uncancelled", lacks(s, "You cancelled it "))
	if left := kerneltest.All(t, app.Fixture, kernel.Cancellations); len(left) != 0 {
		t.Fatalf("expected cancellations cleared after uncancel, got %+v", left)
	}
}

func TestItemOnOpensRequestedOccurrence(t *testing.T) {
	rent := item("rent", "Rent", -1_400_00, day(1, 1))
	app := household(t, 2_380_00, rent)
	spy := &spyRecurringAPI{API: recurring.New(app.Kernel)}

	s := app.Open(t, "/recurring", "/recurring?open=rent&due=2026-04-01", page.Page(spy), page.Copy)
	s.WaitFor("april rent shown", has(s, "Rent is $1,400 every month.", "It is due on Apr 1."))
	if strings.Contains(s.Text(), "It was due on Jan 1.") {
		t.Fatalf("opened overdue Jan 1 instead of requested Apr 1: %s", s.Text())
	}

	found := false
	for _, call := range spy.snapshot() {
		if call == "ItemOn(rent,2026-04-01)" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected ItemOn(rent,2026-04-01) call, got %v", spy.snapshot())
	}
}

func TestOpeningAccountShortAndUnknownRate(t *testing.T) {
	t.Run("account short while household cash covers", func(t *testing.T) {
		app := household(t, 50_00, item("rent", "Rent", -200_00, day(3, 25)))
		savings := domain.Account{
			ID: "savings", Name: "Reserve Savings", Type: domain.TypeSavings, Class: domain.ClassAsset,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(2_000_00),
		}
		kerneltest.Seed(t, app.Fixture, kernel.Accounts, savings)
		s := open(t, app, "/recurring")
		s.WaitFor("qualified account short headline", has(s, "Everyday Checking will be $150 short on Mar 25 (combined household cash stays at least $1,815)."))
	})

	t.Run("missing FX stops forecast with add rate link", func(t *testing.T) {
		yen := item("cloud", "Tokyo Cloud", 0, day(3, 22), func(r *domain.Recurring) { r.Amount = money.New(-1200, "JPY") })
		app := household(t, 2_380_00, append(bills()[1:], yen)...)
		s := open(t, app, "/recurring")
		s.WaitFor("untilUnknown headline", has(s, "Covered until Sunday, when Tokyo Cloud (JPY) has no exchange rate."))
		link := s.Find("link", "Add exchange rate")
		if href, _ := link.Attr("href"); href != "/settings?view=currencies" {
			t.Fatalf("Add exchange rate href = %q, want /settings?view=currencies", href)
		}
	})
}

func TestCalendarCardsOnlyMessage(t *testing.T) {
	cardBill := item("news", "Newspaper", -12_00, day(3, 24), func(r *domain.Recurring) { r.AccountID = "card" })
	app := household(t, 2_380_00, cardBill)
	s := open(t, app, "/recurring?view=calendar")
	s.WaitFor("cards only message", has(s, "1 card charge scheduled in March 2026 ($0 from cash accounts)."))
	if strings.Contains(s.Text(), "Nothing is left to pay in") {
		t.Fatalf("calendar falsely claimed nothing left to pay: %s", s.Text())
	}
}

func TestFormCategoriesFilteredHowHelpAndNextColon(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome})

	s := open(t, app, "/recurring?open=new")
	s.WaitFor("how help text", has(s, "Choose whether you pay manually, the biller drafts automatically (autopay), or CashFlux logs the transaction for you on the due date."))

	// Pre-populate an expense category, then switch to income: category must clear.
	s = open(t, app, "/recurring?open=new&category=subscriptions&way=out")
	s.WaitFor("expense category prefilled", func() bool { return s.Field("Category").Value() == "Subscriptions" })
	s.Press("radio", "You get it")
	s.WaitFor("category cleared on way switch", func() bool { return s.Field("Category").Value() == "" })

	// All items view uses "Next: {day}" with a colon.
	all := open(t, app, "/recurring?view=all")
	all.WaitFor("next with colon", has(all, "Next: "))
}

func TestFilteredEachMonthTitleAndPriceRiseReviewLink(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	s := open(t, app, "/recurring?kind=subscription")
	s.WaitFor("scoped sidebar title", has(s, "Each month (whole household)"))

	unfiltered := open(t, app, "/recurring")
	unfiltered.WaitFor("unfiltered sidebar title", has(unfiltered, "Each month"))
	if strings.Contains(unfiltered.Text(), "Each month (whole household)") {
		t.Fatalf("unfiltered view should not say whole household")
	}

	api := dupFindingsAPI{
		API: recurring.New(app.Kernel),
		rev: recurring.Review{
			Count: 1,
			Prices: []recurring.PriceRise{{
				ItemID: "netflix", Name: "Netflix", Old: usd(15_99), New: usd(17_99), Times: 2,
			}},
		},
	}
	p := app.Open(t, "/recurring", "/recurring?price=netflix", page.Page(api), page.Copy)
	p.WaitFor("review payments link", has(p, "Review payments"))
	link := p.Find("link", "Review payments")
	if href, _ := link.Attr("href"); href != "/transactions?bill=netflix&months=all" {
		t.Fatalf("Review payments href = %q, want /transactions?bill=netflix&months=all", href)
	}
}

func TestWeakGroupStaysFoldedWhenOtherFindingsExist(t *testing.T) {
	app := household(t, 2_380_00, bills()...)
	api := dupFindingsAPI{
		API: recurring.New(app.Kernel),
		rev: recurring.Review{
			Count: 1,
			Found: []recurring.Found{{
				Signature: "sig-strong", Name: "Strong Sub", Certainty: recurring.Likely,
				Amount: usd(-12_00), Low: usd(-12_00), High: usd(-12_00), Rhythm: "monthly", Day: 10, Count: 3,
				AccountID: "checking", First: day(1, 10), Last: day(3, 10),
				Charges: []recurring.Seen{{TransactionID: "t1", Payee: "Strong Sub", Day: day(3, 10), Amount: usd(-12_00)}},
			}},
			Weak: []recurring.Found{{
				Signature: "sig-weak", Name: "Weak Habit", Certainty: recurring.Unlikely,
				Amount: usd(-8_00), Low: usd(-8_00), High: usd(-8_00), Rhythm: "monthly", Day: 5, Count: 3,
				AccountID: "checking", First: day(1, 5), Last: day(3, 5),
				Charges: []recurring.Seen{{TransactionID: "t2", Payee: "Weak Habit", Day: day(3, 5), Amount: usd(-8_00)}},
			}},
		},
	}
	s := app.Open(t, "/recurring", "/recurring?open=check", page.Page(api), page.Copy)
	s.WaitFor("strong finding shown", has(s, "Strong Sub", "Less sure"))
	if strings.Contains(s.Text(), "Weak Habit") {
		t.Fatalf("expected Less sure group folded when Found is also present")
	}
}
