// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Astra #13: proactive Move money on a budget that is neither overspent nor short for bills must
// not auto-preselect an arbitrary donor that silently splits against the user's manual pick.
func TestProactiveMoveUsesOnlyChosenSource(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "entertainment", Name: "Entertainment", CategoryID: "car", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(10000)},
		domain.Budget{ID: "dining", Name: "Dining", CategoryID: "gym", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(8000)},
	)
	ticked := func(s *webuitest.Screen, want ...string) func() bool {
		return func() bool {
			var got []string
			for _, name := range []string{"Entertainment", "Dining"} {
				if on, _ := s.Find("checkbox", name).Attr("aria-checked"); on == "true" {
					got = append(got, name)
				}
			}
			return slices.Equal(got, want)
		}
	}

	s := open(t, app, api, "/budgets?month=2026-02&cover=home")
	s.WaitFor("proactive move form", has(s, "Entertainment", "Dining", "$50 free"))
	enter(s, "Amount", "50")
	s.WaitFor("user prompt without auto donor", has(s, "Choose more budgets, or lower the amount."))
	if !ticked(s)() {
		t.Fatalf("expected no donor auto-selected on proactive move")
	}
	s.Press("checkbox", "Dining")
	s.WaitFor("dining gives full $50", has(s, "gives $50, $30 left", "All covered. $50 moves now."))
	if !ticked(s, "Dining")() {
		t.Fatalf("expected only Dining checked after manual pick")
	}
	inDrawer(s, "Move $50")
	s.WaitFor("move saved", has(s, "Money moved"))
	if ent, din := line(t, api, february, "entertainment"), line(t, api, february, "dining"); ent.Limit != usd(10000) || din.Limit != usd(3000) {
		t.Errorf("Entertainment=%v Dining=%v, want Entertainment=$100 Dining=$30", ent.Limit, din.Limit)
	}
}

// Astra #14: switching January 2027 -> Year -> Month keeps both views in 2027 and preserves member,
// and direct ?view=year&year=2027 targets 2027 in More menu entries instead of today's year.
func TestMonthYearNavigationStaysSynchronized(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
	s := open(t, app, api, "/budgets?month=2027-01&member=ana")
	s.WaitFor("jan 2027 month view", has(s, "January 2027", "Year"))

	s.Press("button", "Year")
	s.WaitFor("2027 year view", has(s, "Budgets in 2027"))
	if got := s.Router().PeekQuery("year"); got != "2027" {
		t.Errorf("after switching to Year, year=%q, want 2027", got)
	}
	if got := s.Router().PeekQuery("member"); got != "ana" {
		t.Errorf("after switching to Year, member=%q, want ana", got)
	}

	s.Press("button", "Month")
	s.WaitFor("back in jan 2027 month view", has(s, "January 2027"))
	if got := s.Router().PeekQuery("month"); got != "2027-01" {
		t.Errorf("after switching back to Month, month=%q, want 2027-01", got)
	}
	if got := s.Router().PeekQuery("member"); got != "ana" {
		t.Errorf("after switching back to Month, member=%q, want ana", got)
	}

	// Direct deep link to ?view=year&year=2027 must target 2027 in More menu (not 2026).
	s2 := open(t, app, api, "/budgets?view=year&year=2027")
	s2.WaitFor("direct 2027 year view", has(s2, "Budgets in 2027"))
	s2.Press("button", "More")
	s2.WaitFor("2027 menu actions", has(s2, "Plan February 2027", "Finish January 2027"))
	s2.Press("button", "Month")
	s2.WaitFor("direct year to month lands in jan 2027", has(s2, "January 2027"))
	if got := s2.Router().PeekQuery("month"); got != "2027-01" {
		t.Errorf("after direct Year->Month, month=%q, want 2027-01", got)
	}
}

func seedSavingsDriverApp(t *testing.T, txns ...domain.Transaction) (*webuitest.App, budgets.API) {
	t.Helper()
	app := webuitest.New(t)
	app.Fixture.Clock.Set(date(3, 20))
	api := budgets.New(app.Fixture.Kernel)
	kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "savings", Name: "Savings", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "ally", Name: "Ally Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Budgets, domain.Budget{
		ID: "save", Name: "Emergency fund", CategoryID: "savings", TrackedTags: []string{"emergency"}, Direction: domain.DirectionSave,
		Scope: domain.ScopeShared, OwnerID: budgets.Shared, Period: domain.PeriodMonthly,
		Limit: usd(50000), EffectiveFrom: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, txns...)
	return app, api
}

// Astra #16: offsetting purchase + refund that net to $0 still shows the Transactions drill-down
// in This period, and transfer-backed savings drivers never link to /transactions?shop=.
func TestBudgetDrawerOffsettingTxnsShowsLink(t *testing.T) {
	app := webuitest.New(t)
	app.Fixture.Clock.Set(date(2, 20))
	api := budgets.New(app.Fixture.Kernel)
	kerneltest.Seed(t, app.Fixture, kernel.Categories, domain.Category{ID: "gear", Name: "Gear", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared})
	kerneltest.Seed(t, app.Fixture, kernel.Budgets,
		domain.Budget{ID: "gear", Name: "Gear", CategoryID: "gear", OwnerID: budgets.Shared, Period: domain.PeriodMonthly, Limit: usd(10000), EffectiveFrom: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)},
	)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "buy60", AccountID: "checking", CategoryID: "gear", Payee: "GearShop", Date: date(2, 10), Amount: usd(-6000)},
		domain.Transaction{ID: "ref60", AccountID: "checking", CategoryID: "gear", Payee: "GearShop", Date: date(2, 12), Amount: usd(6000), MoneyBack: true},
	)
	s := open(t, app, api, "/budgets?month=2026-02&open=gear")
	s.WaitFor("gear drawer", has(s, "This period", "Set amount"))
	if strings.Contains(s.Text(), "Where it went") {
		t.Fatalf("expected Where it went hidden when net spend is $0, got: %s", s.Text())
	}
	links := s.QueryAll(`[role="dialog"] a[href="/transactions?budget=gear&from=2026-02-01&to=2026-02-28"]`)
	if len(links) != 1 {
		t.Fatalf("expected 1 transactions drill-down link in This period, got %d; text=%s", len(links), s.Text())
	}
}

func TestBudgetDrawerTransferDriverLinks(t *testing.T) {
	t.Run("single transfer savings driver links to open transaction", func(t *testing.T) {
		app, api := seedSavingsDriverApp(t,
			domain.Transaction{ID: "tx-save-1", AccountID: "checking", TransferAccountID: "ally", Tags: []string{"emergency"}, Date: date(3, 5), Payee: "Ally Savings", Amount: usd(-25000)},
			domain.Transaction{ID: "tx-save-in", AccountID: "ally", TransferAccountID: "checking", Tags: []string{"emergency"}, Date: date(3, 5), Payee: "Ally Savings", Amount: usd(25000)},
		)
		s := open(t, app, api, "/budgets?month=2026-03&open=save")
		s.WaitFor("savings drawer", has(s, "Where it went", "Ally Savings"))
		if links := s.QueryAll(`[role="dialog"] a[href="/transactions?open=tx-save-1"]`); len(links) != 1 {
			t.Fatalf("expected 1 open-transaction link for single transfer, got %d; text=%s", len(links), s.Text())
		}
		if bad := s.QueryAll(`[role="dialog"] a[href*="shop="]`); len(bad) != 0 {
			t.Errorf("single transfer driver must not link to ?shop=, found %d", len(bad))
		}
	})

	t.Run("multi-transfer savings driver links to budget date range", func(t *testing.T) {
		app, api := seedSavingsDriverApp(t,
			domain.Transaction{ID: "tx-1", AccountID: "checking", TransferAccountID: "ally", Tags: []string{"emergency"}, Date: date(3, 5), Payee: "Ally Savings", Amount: usd(-20000)},
			domain.Transaction{ID: "tx-1-in", AccountID: "ally", TransferAccountID: "checking", Tags: []string{"emergency"}, Date: date(3, 5), Payee: "Ally Savings", Amount: usd(20000)},
			domain.Transaction{ID: "tx-2", AccountID: "checking", TransferAccountID: "ally", Tags: []string{"emergency"}, Date: date(3, 12), Payee: "ally savings", Amount: usd(-15000)},
			domain.Transaction{ID: "tx-2-in", AccountID: "ally", TransferAccountID: "checking", Tags: []string{"emergency"}, Date: date(3, 12), Payee: "ally savings", Amount: usd(15000)},
		)
		s := open(t, app, api, "/budgets?month=2026-03&open=save")
		s.WaitFor("savings drawer", has(s, "Where it went", "Ally Savings"))
		found := false
		for _, a := range s.QueryAll(`[role="dialog"] section a`) {
			href, _ := a.Attr("href")
			if strings.Contains(href, "shop=") {
				t.Errorf("multi-transfer driver must not link to ?shop=, got %q", href)
			}
			if href == "/transactions?budget=save&from=2026-03-01&to=2026-03-31" && strings.Contains(a.Text(), "Ally Savings") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected multi-transfer driver row to link to budget/date range")
		}
	})
}
