// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A budget for saving that is behind needs money; it is not over.
func TestABudgetForSavingThatIsBehind(t *testing.T) {
	h := household(t)
	save := func(id, name string, target int64) domain.Budget {
		return domain.Budget{ID: id, Name: name, CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(target), Direction: domain.DirectionSave}
	}
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, save("groceries", "Rainy days", 100000))
	s := h.open(t, "/")
	s.WaitFor("one", has(s, "Rainy days still needs $1,000."))
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, save("holidays", "Holidays", 90000))
	s = h.open(t, "/")
	s.WaitFor("two", has(s, "2 budgets for saving still need money."))
}

func TestABudgetOfOneMember(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Budgets, domain.Budget{ID: "groceries", Name: "Groceries", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(40000),
		Scope: domain.ScopeIndividual, OwnerID: "ana"})
	s := h.open(t, "/")
	s.WaitFor("whose it is", has(s, "Only what Ana spends"))
}

// longAgo gives a household records from more than a year ago, so that a chart covers all of the time
// that was chosen. Together they come to nothing.
func longAgo(t *testing.T, h home) {
	t.Helper()
	day := time.Date(2025, time.February, 3, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "old in", AccountID: "checking", Date: day, Payee: "Acme", Amount: usd(50000)},
		domain.Transaction{ID: "old out", AccountID: "checking", Date: day, Payee: "Landlord", Amount: usd(-50000)})
}

func TestTiles(t *testing.T) {
	h := household(t)
	longAgo(t, h)
	s := h.open(t, "/")
	for _, text := range []string{
		"Groceries is $38 over.", "$438.00 of $400.00", "$38.00 over",
		"March so far", "You have spent $438.", "56% of what came in",
		"Trader Joe’s", "−$438.00", "+$1,000.00", "Without a category",
		"1 late, 2 open.", "was due Mar 16",
		"Your net worth is $2,562, $562 more than at the start of March.", "The last 6 months",
	} {
		s.WaitFor(text, has(s, text))
	}
	leads(t, s, "Went out", "/transactions?flow=out&from=2026-03-01&to=2026-03-18")
	leads(t, s, "Trader Joe’s", "/transactions?open=shop")
	leads(t, s, "Reports", "/reports?month=2026-03")
}

func TestTilesToAdd(t *testing.T) {
	h := household(t)
	if _, err := h.api.SetHidden(t.Context(), []string{dashboard.TileAccounts, dashboard.TileBills, dashboard.TileBreakdown, dashboard.TileGoals, dashboard.TileCashFlow, dashboard.TileForecast}, false); err != nil {
		t.Fatal(err)
	}
	s := h.open(t, "/")
	for _, text := range []string{
		"1 bill, $96, until Mar 31.", "Everyday checking", "Groceries took 100% of what you spent in March.", "1 of 1 goal is on track.", "$0.00 of $700.00", "by September 2026",
		"You kept $562 in March.", "You will have about $2,466 in 30 days.",
	} {
		s.WaitFor(text, has(s, text))
	}
}

func TestWhatChanged(t *testing.T) {
	h := household(t)
	h.Visit = func(ctx context.Context, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error) {
		return do(ctx)
	}
	if _, err := h.api.Visit(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.Clock.Set(kerneltest.Now.AddDate(0, 0, 2))
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "bonus", AccountID: "checking", Date: on(3, 20), Payee: "Acme", Amount: usd(64000)})
	s := h.open(t, "/")
	s.WaitFor("the title", has(s, "Since Mar 18"))
	s.WaitFor("net worth", has(s, "Your net worth is up $640."))
	s.WaitFor("the account", has(s, "Everyday checking moved the most"))
	s.WaitFor("the reasons", has(s, "$640 from money in and out, $0 from balance updates"))
	s.Press("button", "Got it")
	s.WaitFor("the tile to go", lacks(s, "Your net worth is up $640."))
	s.WaitFor("the message", has(s, "Changes marked as seen"))
	s.Press("button", "Undo")
	s.WaitFor("the tile to return", has(s, "Your net worth is up $640."))
}

func TestTileOptions(t *testing.T) {
	h := household(t)
	longAgo(t, h)
	s := h.open(t, "/?edit=worth")
	s.Press("button", "1 year")
	s.WaitFor("the longer chart", has(s, "The last 12 months"))
	s.WaitFor("the message", has(s, "Options saved"))
	s.Press("button", "Undo")
	s.WaitFor("the shorter chart", has(s, "The last 6 months"))
}

func TestArranging(t *testing.T) {
	h := household(t)
	s := h.open(t, "/?open=tiles")
	s.WaitFor("the list", has(s, "On this page"))
	board := func() string {
		saved, err := h.api.Arrangement(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, tile := range saved.Tiles {
			if !saved.Hidden.IsHidden(tile.ID) {
				ids = append(ids, tile.ID)
			}
		}
		return strings.Join(ids, " ")
	}
	before := board()
	s.Press("button", "Move Budgets up")
	s.WaitFor("the message", has(s, "Tile moved"))
	if got := board(); !strings.HasPrefix(got, "budgets changes") {
		t.Errorf("Budgets went up to %q", got)
	}
	s.Press("button", "Undo")
	s.WaitFor("the old order", func() bool { return board() == before })
	s.Press("button", "Add Goals")
	s.WaitFor("the new tile", has(s, "1 of 1 goal is on track."))
}

func TestGoalsTileExcludesUnratedFromDenominator(t *testing.T) {
	h := household(t)
	if _, err := h.api.SetHidden(t.Context(), []string{dashboard.TileGoals}, false); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Goals, domain.Goal{
		ID: "kyoto", Name: "Trip to Kyoto", TargetAmount: money.New(500000, "JPY"), CurrentAmount: money.New(0, "JPY"), TargetDate: on(12, 1),
		Allocations: []domain.GoalAllocation{{AccountID: "checking", Amount: usd(5000)}},
	})
	s := h.open(t, "/")
	s.WaitFor("counted denominator", has(s, "1 of 1 goal is on track."))
	s.WaitFor("excluded note", has(s, "Not counted: Trip to Kyoto, which needs an exchange rate for JPY."))
}

func TestGoalsTileLeavesPausedGoalsOut(t *testing.T) {
	h := household(t)
	if _, err := h.api.SetHidden(t.Context(), []string{dashboard.TileGoals}, false); err != nil {
		t.Fatal(err)
	}
	paused := trip(70000)
	paused.PausedUntil = on(12, 1)
	kerneltest.Seed(t, h.Fixture, kernel.Goals, paused)
	s := h.open(t, "/")
	s.WaitFor("a paused goal is not on track", has(s, "1 goal is paused."))
	s.WaitFor("its row says so", has(s, "Paused"))
	if has(s, "of 1 goal is on track.")() {
		t.Error("a paused goal is counted as on track")
	}
}

func TestBudgetsTilePartialOnTrackAndMissingTxnCurrency(t *testing.T) {
	h := household(t)
	yen := domain.Account{ID: "yen", Name: "Yen Cash", Type: domain.TypeCash, Class: domain.ClassAsset, Currency: "JPY", OpeningBalance: money.New(50000, "JPY")}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, yen)
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "fun", Name: "Fun"})
	kerneltest.Seed(t, h.Fixture, kernel.Budgets,
		domain.Budget{ID: "groceries", Name: "Groceries", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(100000)},
		domain.Budget{ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(20000)})
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "trip", AccountID: "yen", CategoryID: "fun", Date: on(3, 10), Payee: "Arcade", Amount: money.New(-1000, "JPY")})
	s := h.open(t, "/")
	s.WaitFor("partial on track", has(s, "1 counted budget is on track."))
	s.WaitFor("missing currency", has(s, "Fun cannot be worked out without an exchange rate for JPY."))
}

func TestHouseholdWorthSurfacesMissingFX(t *testing.T) {
	h := household(t)
	yen := domain.Account{ID: "yen", Name: "Tokyo Cash", Type: domain.TypeCash, Class: domain.ClassAsset, Currency: "JPY", OwnerID: "ben", OpeningBalance: money.New(10000, "JPY")}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, yen)
	s := h.open(t, "/?member=ana")
	s.WaitFor("household missing fx", has(s, "That leaves out amounts in JPY, which have no exchange rate."))
}
