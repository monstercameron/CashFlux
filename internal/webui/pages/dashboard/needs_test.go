// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
)

// A label or the focus finds only the first element with an id. The household has two things to decide
// now, each with a button of its own, and more in the list beside the page.
func TestNoIDTwice(t *testing.T) {
	for address, text := range map[string]string{"/": "Electricity of $96 is due tomorrow.", "/?open=look": "“Buy paint” is marked as important."} {
		s := household(t).open(t, address)
		s.WaitFor("the page", has(s, text))
		seen := map[string]bool{}
		for _, el := range s.QueryAll("[id]") {
			id, _ := el.Attr("id")
			if seen[id] {
				t.Errorf("%s has two elements with the id %q", address, id)
			}
			seen[id] = true
		}
	}
}

func TestDebtMinimumLinksToTransferForm(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "family-loan", Name: "Family Loan", Type: domain.TypeLoan, Class: domain.ClassLiability,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD",
		OpeningBalance: usd(-5000_00), MinPayment: usd(100_00), DueDayOfMonth: 19,
	})
	s := app.open(t, "/?open=look")
	s.WaitFor("debt minimum need", has(s, "$100 on Family Loan is due tomorrow."))
	links := s.QueryAll(`[role="dialog"] a[href="/accounts?open=transfer&to=family-loan&amount=100.00"]`)
	if len(links) != 1 {
		t.Fatalf("expected 1 transfer link for debt minimum in Look drawer, got %d", len(links))
	}
	if got := links[0].Text(); got != "Pay" {
		t.Errorf("debt minimum action label = %q, want Pay", got)
	}
}

func TestPhoneShowsNeedsFirstAndKeepsThingsToLookAtLink(t *testing.T) {
	hld := household(t)
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := page.Page(hld.api)
	s := hld.Open(t, "/", "/", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("urgent need and sum", has(s, "Groceries is $38 over", "How this adds up", "things to look at"))
	text := s.Text()
	needPos := strings.Index(text, "Groceries is $38 over")
	sumPos := strings.Index(text, "How this adds up")
	if needPos < 0 || sumPos < 0 || needPos > sumPos {
		t.Fatalf("on phone, urgent need (pos %d) should appear before sum/chart (pos %d)", needPos, sumPos)
	}
}

func TestPhoneAndDesktopKeepSameCashOrder(t *testing.T) {
	for _, phone := range []bool{false, true} {
		name := "desktop"
		if phone {
			name = "phone"
		}
		t.Run(name, func(t *testing.T) {
			hld := household(t)
			window := observers.NewMocks()
			window.SetMediaQuery(ds.BelowMD, phone)
			build := page.Page(hld.api)
			s := hld.Open(t, "/", "/", func(ctx context.Context, rc *router.Context) h.Node {
				return build(observers.WithMocks(ctx, window), rc)
			}, page.Copy)
			s.WaitFor("need, chart and sum", has(s, "Groceries is $38 over", "Cash after bills: $2,466 left until Mar 31.", "How this adds up"))
			text := s.Text()
			needPos := strings.Index(text, "Groceries is $38 over")
			chartPos := strings.Index(text, "Cash after bills: $2,466 left until Mar 31.")
			sumPos := strings.Index(text, "How this adds up")
			if !(needPos >= 0 && needPos < chartPos && chartPos < sumPos) {
				t.Fatalf("%s: expected urgent need < cash chart < How this adds up, got need=%d chart=%d sum=%d", name, needPos, chartPos, sumPos)
			}
		})
	}
}

// R7-14-4: on a wide window with an overdraft, three late bills and two overspent budgets, the
// urgent list stands above the chart in order (overdraft, collapsed late bills, budgets, chart),
// and the headline never says "Your bills are covered" while bills are late.
func TestWideWindowShowsUrgentBeforeChartAndDoesNotSayCoveredWhenLate(t *testing.T) {
	hld := household(t)
	// Add a big savings balance so after overdraft and late bills, bills are payable but goals fall short.
	sav := checking(400000)
	sav.ID, sav.Name, sav.Type = "savings", "Savings", domain.TypeSavings
	over := checking(-182000)
	over.ID, over.Name = "over", "Joint Checking"
	kerneltest.Seed(t, hld.Fixture, kernel.Accounts, sav, over)

	// Three late bills totaling $2,010.
	b1, b2, b3 := bill(100000), bill(60000), bill(41000)
	b1.ID, b1.Label, b1.NextDue = "rent", "Rent", on(3, 5)
	b2.ID, b2.Label, b2.NextDue = "car", "Car loan", on(3, 8)
	b3.ID, b3.Label, b3.NextDue = "gym", "Gym", on(3, 10)
	kerneltest.Seed(t, hld.Fixture, kernel.Recurring, b1, b2, b3)

	// A second overspent budget besides Groceries, plus a large goal so GoalsShort is reached.
	kerneltest.Seed(t, hld.Fixture, kernel.Categories, domain.Category{ID: "subs", Name: "Subscriptions"})
	kerneltest.Seed(t, hld.Fixture, kernel.Budgets, domain.Budget{ID: "subs", CategoryID: "subs", Period: domain.PeriodMonthly, Limit: usd(5000)})
	kerneltest.Seed(t, hld.Fixture, kernel.Transactions, domain.Transaction{ID: "sub1", AccountID: "savings", CategoryID: "subs", Date: on(3, 12), Amount: usd(-9997)})
	big := trip(9000000)
	big.ID, big.Name = "big", "Big goal"
	kerneltest.Seed(t, hld.Fixture, kernel.Goals, big)

	// Wide window: BelowMD is false (default mock).
	s := hld.open(t, "/")
	s.WaitFor("urgent items and chart", has(s, "Joint Checking is overdrawn by $1,820.", "3 payments are late, $2,010.", "Subscriptions is $49.97 over", "How this adds up"))
	text := s.Text()
	if strings.Contains(text, "Your bills are covered") {
		t.Fatalf("headline claims bills are covered while three bills are late:\n%s", text)
	}
	overPos := strings.Index(text, "Joint Checking is overdrawn by $1,820.")
	latePos := strings.Index(text, "3 payments are late, $2,010.")
	budgetPos := strings.Index(text, "Subscriptions is $49.97 over")
	chartPos := strings.Index(text, "Cash after bills:")
	if !(overPos >= 0 && overPos < latePos && latePos < budgetPos && budgetPos < chartPos) {
		t.Fatalf("wrong order on wide window: overdraft=%d late=%d budget=%d chart=%d", overPos, latePos, budgetPos, chartPos)
	}
	// The collapsed late-bills entry links to Bills.
	if links := s.QueryAll(`a[href="/recurring"]`); len(links) == 0 {
		t.Fatal("collapsed late-bills entry does not link to /recurring")
	}
}

// Both are settled by moving money into the account, and the form opens with the amount.
func TestAShortAccountAndACardOverItsLimitLeadToMovingMoney(t *testing.T) {
	app := household(t)
	card := domain.Account{ID: "visa", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(-1250_00), CreditLimit: usd(1000_00)}
	bank := domain.Account{ID: "bills", Name: "Bills account", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: usd(300_00)}
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, card, bank)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{ID: "rent-now", Label: "Rent", Amount: usd(-450_00), Cadence: domain.CadenceMonthly, NextDue: app.Fixture.Kernel.Now(), AccountID: "bills"})
	s := app.open(t, "/?open=look")
	s.WaitFor("the account", has(s, "Bills account may be short by $150 from today."))
	s.WaitFor("the card", has(s, "Visa is $250 over its limit."))
	for address, label := range map[string]string{
		"/accounts?open=transfer&to=bills&amount=150.00": "Move money", "/accounts?open=transfer&to=visa&amount=250.00": "Pay",
	} {
		links := s.QueryAll(`[role="dialog"] a[href="` + address + `"]`)
		if len(links) != 1 || links[0].Text() != label {
			t.Errorf("%d links to %s, want one that says %q", len(links), address, label)
		}
	}
}

// Home says in one line that pay did not come, and leads to the place that asks about each day.
func TestPayThatDidNotComeIsOneNeed(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{ID: "side", Label: "Side job", Amount: usd(300_00), Cadence: domain.CadenceWeekly,
		NextDue: app.Clock.Now().AddDate(0, 0, -20), AccountID: "checking"})
	s := app.open(t, "/?open=look") // Three other things are more pressing in this household.
	s.WaitFor("the line", has(s, "3 payments to you have not come in yet, $900 together."))
	if links := s.QueryAll(`a[href="/recurring?open=check"]`); len(links) == 0 {
		t.Error("no way to the question")
	}
}
