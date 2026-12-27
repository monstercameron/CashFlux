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
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestInvestmentsMoveKeepsPastTax(t *testing.T) {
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

	addAcct := func(id, name string, typ domain.AccountType) {
		t.Helper()
		start := money.New(5000_00, "USD")
		if _, err := h.Accounts.Add(ctx, accounts.Draft{
			ID:      id,
			Details: accountedit.Details{Name: name, Type: typ, Currency: "USD", OwnerID: domain.GroupOwnerID},
			Start:   &accounts.Start{Amount: start},
		}); err != nil {
			t.Fatalf("Accounts.Add(%s): %v", id, err)
		}
	}
	addAcct("a-brok", "Taxable Brokerage", domain.TypeInvestment)
	addAcct("a-roth", "Roth IRA", domain.TypeRetirement)

	paid := money.New(1000_00, "USD")
	if _, err := h.Investments.Add(ctx, investments.Draft{
		ID: "h-vti", AccountID: "a-brok",
		Details: investments.Details{Ticker: "VTI", Name: "Vanguard Total Stock", Class: investments.Stocks},
		Shares:  10 * 100_000_000, Paid: &paid, Bought: time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("Investments.Add: %v", err)
	}
	held, err := h.Investments.Holding(ctx, "h-vti")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Investments.Sell(ctx, investments.Order{
		ID: "s-1", HoldingID: "h-vti", Day: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC),
		Shares: 5 * 100_000_000, Received: money.New(1500_00, "USD"), Pick: investments.OldestFirst, Stamp: held.Stamp,
	}); err != nil {
		t.Fatalf("Investments.Sell: %v", err)
	}

	// Move remaining 5 shares to Roth IRA.
	form, err := h.Investments.Form(ctx, "h-vti")
	if err != nil {
		t.Fatal(err)
	}
	edit := *form.Edit
	edit.AccountID = "a-roth"
	receipt, err := h.Investments.Edit(ctx, edit)
	if err != nil {
		t.Fatalf("Investments.Edit move: %v", err)
	}

	// Past sale stays in Taxable Brokerage, so 2026 taxable LongGain remains $1,000.00.
	taxAfter, err := h.Reports.Tax(ctx, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if taxAfter.Sales == nil || taxAfter.Sales.LongGain != money.New(1000_00, "USD") {
		t.Fatalf("Reports.Tax(2026) after move = %+v, want LongGain=$1,000.00", taxAfter.Sales)
	}

	// Undo and Redo work cleanly.
	undoRec, err := h.Kernel.Undo(ctx, receipt)
	if err != nil {
		t.Fatalf("Undo move: %v", err)
	}
	if _, err := h.Kernel.Undo(ctx, undoRec); err != nil {
		t.Fatalf("Redo move: %v", err)
	}

	// Archive the old brokerage; taking the sale back still restores shares to the holding in Roth IRA.
	if _, err := h.Accounts.SetArchived(ctx, "a-brok", true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Investments.TakeBack(ctx, "s-1"); err != nil {
		t.Fatalf("TakeBack after move + archive: %v", err)
	}
	after, err := h.Investments.Holding(ctx, "h-vti")
	if err != nil {
		t.Fatal(err)
	}
	if after.AccountID != "a-roth" || after.Shares != 10*100_000_000 {
		t.Fatalf("holding after TakeBack = %+v, want 10 shares in a-roth", after.Row)
	}
}
