// SPDX-License-Identifier: MIT

package apphost_test

import (
	"context"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestNotificationsWinsNetWorthAsOfAndSavingBudgets verifies that Notifications.Wins ignores
// future-dated transactions in NetWorthReached (and picks them up once their day arrives without
// any save) and judges monthly saving budgets as kept only when their target is reached.
func TestNotificationsWinsNetWorthAsOfAndSavingBudgets(t *testing.T) {
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	now := time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC)
	app.SetClock(func() time.Time { return now })
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
	host, err := apphost.New(app, apphost.Options{Device: new(household.Memory)})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	ctx := context.Background()
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	ptr := func(m money.Money) *money.Money { return &m }
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

	for _, a := range []accounts.Draft{
		{ID: "a-chk", Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID}, Start: &accounts.Start{Amount: usd(1000_00)}},
		{ID: "a-sav", Details: accountedit.Details{Name: "Savings", Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID}, Start: &accounts.Start{Amount: usd(0)}},
	} {
		if _, err := host.Accounts.Add(ctx, a); err != nil {
			t.Fatalf("Accounts.Add %s: %v", a.ID, err)
		}
	}
	if _, err := host.Categories.Add(ctx, categories.Draft{ID: "c-sal", Name: "Salary", Kind: categories.Income}); err != nil {
		t.Fatalf("Categories.Add: %v", err)
	}
	// Future deposit 10 days ahead: NetWorth today is $1,000, not $16,000.
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-fut", AccountID: "a-chk", CategoryID: "c-sal", Day: day(2026, 3, 30),
		Amount: ptr(usd(15000_00)), ComesIn: true, Payee: "Future Bonus",
	}); err != nil {
		t.Fatalf("Transactions.Add: %v", err)
	}
	// Saving budget in Feb ($500 target): saved only $10 (shortfall).
	if _, err := host.Budgets.Add(ctx, budgets.Draft{
		ID: "b-sav-short", Name: "Save Short", OwnerID: budgets.Shared, Tags: []string{"save-short"},
		Period: budgets.Monthly, Amount: usd(500_00), Day: day(2026, 2, 1), Saving: true,
	}); err != nil {
		t.Fatalf("Budgets.Add short: %v", err)
	}
	trShort, err := host.Accounts.Transfer(ctx, accounts.Transfer{
		ID: "tr-short", FromAccountID: "a-chk", ToAccountID: "a-sav", Amount: usd(10_00), Day: day(2026, 2, 10), Description: "Tiny save",
	})
	if err != nil {
		t.Fatalf("Transfer short: %v", err)
	}
	refs, err := host.Transactions.Refs(ctx, []string{trShort.OutID})
	if err != nil {
		t.Fatalf("Refs: %v", err)
	}
	if _, err := host.Transactions.Change(ctx, transactions.Change{Transactions: refs, AddTags: []string{"save-short"}}); err != nil {
		t.Fatalf("Tag short: %v", err)
	}

	nw, err := host.NetWorth.Page(ctx, networth.View{})
	if err != nil {
		t.Fatalf("NetWorth.Page: %v", err)
	}
	wins, err := host.Notifications.Wins(ctx)
	if err != nil {
		t.Fatalf("Notifications.Wins: %v", err)
	}
	for _, w := range wins {
		if w.Kind == notifications.NetWorthReached {
			t.Errorf("NetWorthReached celebrated early (%v) while NetWorth today is %v", w.Amount, nw.Net.Amount)
		}
		if w.Kind == notifications.BudgetsKept && w.Count > 0 {
			t.Errorf("BudgetsKept=%d celebrated saving budget shortfall", w.Count)
		}
	}

	// Now add a saving budget that exceeded its target ($600 saved of $500 target): must count as 1 kept.
	if _, err := host.Budgets.Add(ctx, budgets.Draft{
		ID: "b-sav-met", Name: "Save Met", OwnerID: budgets.Shared, Tags: []string{"save-met"},
		Period: budgets.Monthly, Amount: usd(500_00), Day: day(2026, 2, 1), Saving: true,
	}); err != nil {
		t.Fatalf("Budgets.Add met: %v", err)
	}
	trMet, err := host.Accounts.Transfer(ctx, accounts.Transfer{
		ID: "tr-met", FromAccountID: "a-chk", ToAccountID: "a-sav", Amount: usd(600_00), Day: day(2026, 2, 15), Description: "Full save",
	})
	if err != nil {
		t.Fatalf("Transfer met: %v", err)
	}
	metRefs, err := host.Transactions.Refs(ctx, []string{trMet.OutID})
	if err != nil {
		t.Fatalf("Refs met: %v", err)
	}
	if _, err := host.Transactions.Change(ctx, transactions.Change{Transactions: metRefs, AddTags: []string{"save-met"}}); err != nil {
		t.Fatalf("Tag met: %v", err)
	}
	winsMet, err := host.Notifications.Wins(ctx)
	if err != nil {
		t.Fatalf("Notifications.Wins met: %v", err)
	}
	if !slices.ContainsFunc(winsMet, func(w notifications.Win) bool { return w.Kind == notifications.BudgetsKept && w.Count == 1 }) {
		t.Errorf("expected BudgetsKept=1 for met saving budget, got %+v", winsMet)
	}

	// Advance clock to Mar 30 without any save: NetWorthReached $10,000 now appears.
	now = time.Date(2026, 3, 30, 12, 0, 0, 0, time.UTC)
	wins30, err := host.Notifications.Wins(ctx)
	if err != nil {
		t.Fatalf("Notifications.Wins Mar 30: %v", err)
	}
	if !slices.ContainsFunc(wins30, func(w notifications.Win) bool { return w.Kind == notifications.NetWorthReached }) {
		t.Errorf("expected NetWorthReached on Mar 30 after future deposit's day arrived, got %+v", wins30)
	}
}
