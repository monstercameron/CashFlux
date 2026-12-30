// SPDX-License-Identifier: MIT

package apphost_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestArchivedAccountSalesAndDividendsStayVisible(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return now })
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
	h, err := apphost.New(app, apphost.Options{Device: new(household.Memory)})
	if err != nil {
		t.Fatal(err)
	}

	addAcct := func(id, name string, open int64) {
		t.Helper()
		start := money.New(open, "USD")
		if _, err := h.Accounts.Add(ctx, accounts.Draft{
			ID:      id,
			Details: accountedit.Details{Name: name, Type: domain.TypeInvestment, Currency: "USD", OwnerID: domain.GroupOwnerID},
			Start:   &accounts.Start{Amount: start},
		}); err != nil {
			t.Fatalf("Accounts.Add(%s): %v", id, err)
		}
	}
	addAcct("a-brok1", "Active Brokerage", 5000_00)
	addAcct("a-brok2", "Old Brokerage", 2000_00)
	if _, err := h.Categories.Add(ctx, categories.Draft{ID: "c-div", Name: "Dividends", Kind: categories.Income}); err != nil {
		t.Fatal(err)
	}

	paid := money.New(1000_00, "USD")
	if _, err := h.Investments.Add(ctx, investments.Draft{
		ID: "h-old", AccountID: "a-brok2",
		Details: investments.Details{Ticker: "AAPL", Name: "Apple", Class: investments.Stocks},
		Shares:  10 * 100_000_000, Paid: &paid, Bought: time.Date(2025, 1, 10, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Investments.RecordIncome(ctx, investments.Income{
		ID: "d-old", HoldingID: "h-old", Day: time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC),
		Amount: money.New(120_00, "USD"), CategoryID: "c-div", Description: "AAPL dividend",
	}); err != nil {
		t.Fatal(err)
	}
	held, err := h.Investments.Holding(ctx, "h-old")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Investments.Sell(ctx, investments.Order{
		ID: "s-old", HoldingID: "h-old", Day: time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC),
		Shares: 10 * 100_000_000, Received: money.New(1500_00, "USD"), Pick: investments.OldestFirst, Stamp: held.Stamp,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.SetArchived(ctx, "a-brok2", true); err != nil {
		t.Fatal(err)
	}

	// Reports.Tax and Investments.Page agree on the 2026 realized gain from the archived account.
	tax, err := h.Reports.Tax(ctx, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if tax.Sales == nil || tax.Sales.LongGain != money.New(500_00, "USD") {
		t.Fatalf("Reports.Tax(2026).Sales = %+v, want LongGain=$500.00", tax.Sales)
	}
	inv, err := h.Investments.Page(ctx, investments.View{})
	if err != nil {
		t.Fatal(err)
	}
	if inv.Total.Amount != money.New(5000_00, "USD") || len(inv.Accounts) != 1 {
		t.Fatalf("Investments.Page owned now = total %v accounts %d, want $5000 / 1", inv.Total.Amount, len(inv.Accounts))
	}
	if len(inv.Sales) != 1 || inv.Sales[0].Year != 2026 || inv.Sales[0].Gain.Amount != money.New(500_00, "USD") {
		t.Fatalf("Investments.Page.Sales = %+v, want 2026 gain $500.00", inv.Sales)
	}

	// Dividend income from the archived account stays counted in Reports.Page.
	rep, err := h.Reports.Page(ctx, reports.View{
		Time: reports.Time{Kind: reports.Year, From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.In.Amount != money.New(120_00, "USD") {
		t.Fatalf("Reports.Page(2026) income = %v, want $120.00 dividend from archived account", rep.In.Amount)
	}
}
