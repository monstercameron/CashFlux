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
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestNotificationsAlertsAndStreakUseCountedMoney verifies that LargeCharge, UnusualCharge,
// Paycheck, and NoSpendStreak ignore balance checkpoints, report-excluded entries, and linked
// refunds, and judge refunded purchases by what is left after their refund.
func TestNotificationsAlertsAndStreakUseCountedMoney(t *testing.T) {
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
	refOf := func(id string) transactions.Ref {
		t.Helper()
		refs, err := host.Transactions.Refs(ctx, []string{id})
		if err != nil || len(refs) != 1 {
			t.Fatalf("Refs(%s): %v %v", id, refs, err)
		}
		return refs[0]
	}

	for _, a := range []accounts.Draft{
		{ID: "a-chk", Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID}, Start: &accounts.Start{Amount: usd(5000_00)}},
		{ID: "a-chk2", Details: accountedit.Details{Name: "Checking 2", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID}, Start: &accounts.Start{Amount: usd(2000_00)}},
	} {
		if _, err := host.Accounts.Add(ctx, a); err != nil {
			t.Fatalf("Accounts.Add %s: %v", a.ID, err)
		}
	}
	if _, err := host.Categories.Add(ctx, categories.Draft{ID: "c-shop", Name: "Shopping", Kind: categories.Spending}); err != nil {
		t.Fatalf("Categories.Add: %v", err)
	}

	// Build a merchant baseline in Feb so Corner Shop has >= 3 prior expenses, leaving a 37-day streak since Feb 10.
	for i, d := range []int{1, 4, 7, 10} {
		if _, err := host.Transactions.Add(ctx, transactions.Draft{
			ID: "t-base-" + string(rune('a'+i)), AccountID: "a-chk", CategoryID: "c-shop", Day: day(2026, 2, d),
			Amount: ptr(usd(20_00)), ComesIn: false, Payee: "Corner Shop",
		}); err != nil {
			t.Fatalf("Add baseline: %v", err)
		}
	}

	// 1. 100%-refunded $800 purchase at Corner Shop (would trigger LargeCharge, UnusualCharge, Paycheck, and break streak if raw).
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-buy", AccountID: "a-chk", CategoryID: "c-shop", Day: day(2026, 3, 17),
		Amount: ptr(usd(800_00)), ComesIn: false, Payee: "Corner Shop",
	}); err != nil {
		t.Fatalf("Add buy: %v", err)
	}
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-ref", AccountID: "a-chk", CategoryID: "c-shop", Day: day(2026, 3, 18),
		Amount: ptr(usd(800_00)), ComesIn: true, Payee: "Corner Shop Refund",
	}); err != nil {
		t.Fatalf("Add refund: %v", err)
	}
	if _, err := host.Transactions.Link(ctx, transactions.Link{
		Transaction: refOf("t-ref"), Kind: transactions.LinkRefund, RecordID: "t-buy",
	}); err != nil {
		t.Fatalf("Link refund: %v", err)
	}

	// 2. Balance checkpoints up (+$1,000) and down (-$700).
	if _, err := host.Accounts.SetBalance(ctx, "a-chk", accounts.BalanceUpdate{
		EntryID: "bal-up", Target: usd(5920_00), Day: day(2026, 3, 18), Description: "Check Up",
	}); err != nil {
		t.Fatalf("SetBalance up: %v", err)
	}
	if _, err := host.Accounts.SetBalance(ctx, "a-chk2", accounts.BalanceUpdate{
		EntryID: "bal-down", Target: usd(1300_00), Day: day(2026, 3, 19), Description: "Check Down",
	}); err != nil {
		t.Fatalf("SetBalance down: %v", err)
	}

	// 3. Report-excluded $900 expense at Corner Shop.
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-excl", AccountID: "a-chk", CategoryID: "c-shop", Day: day(2026, 3, 19),
		Amount: ptr(usd(900_00)), ComesIn: false, Payee: "Corner Shop", LeftOut: true,
	}); err != nil {
		t.Fatalf("Add excluded: %v", err)
	}

	wins, err := host.Notifications.Wins(ctx)
	if err != nil {
		t.Fatalf("Wins: %v", err)
	}
	raised, err := host.Notifications.Check(ctx)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if !slices.ContainsFunc(wins, func(w notifications.Win) bool { return w.Kind == notifications.DaysWithoutSpend }) {
		t.Errorf("NoSpendStreak broken by refunded/checkpoint/excluded entries: %+v", wins)
	}
	for _, a := range raised.New {
		switch a.Kind {
		case notifications.LargeCharge, notifications.UnusualCharge, notifications.Paycheck:
			t.Errorf("false %s alert on %s (%q)", a.Kind, a.About.ID, a.Title.String())
		}
	}

	// 4. Partially refunded purchase: $800 buy with $200 refund -> alerts as LargeCharge for $600 (net after refund).
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-part-buy", AccountID: "a-chk", CategoryID: "c-shop", Day: day(2026, 3, 19),
		Amount: ptr(usd(800_00)), ComesIn: false, Payee: "Hardware",
	}); err != nil {
		t.Fatalf("Add partial buy: %v", err)
	}
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-part-ref", AccountID: "a-chk", CategoryID: "c-shop", Day: day(2026, 3, 19),
		Amount: ptr(usd(200_00)), ComesIn: true, Payee: "Hardware Partial Refund",
	}); err != nil {
		t.Fatalf("Add partial refund: %v", err)
	}
	if _, err := host.Transactions.Link(ctx, transactions.Link{
		Transaction: refOf("t-part-ref"), Kind: transactions.LinkRefund, RecordID: "t-part-buy",
	}); err != nil {
		t.Fatalf("Link partial refund: %v", err)
	}

	raised2, err := host.Notifications.Check(ctx)
	if err != nil {
		t.Fatalf("Check partial: %v", err)
	}
	foundNet := false
	for _, a := range raised2.New {
		if a.Kind == notifications.LargeCharge && a.About.ID == "t-part-buy" {
			foundNet = true
			if a.Amount == nil || *a.Amount != usd(600_00) {
				t.Errorf("LargeCharge amount for partially refunded purchase = %v, want $600.00", a.Amount)
			}
		}
		if a.Kind == notifications.Paycheck && a.About.ID == "t-part-ref" {
			t.Errorf("Paycheck fired on partial refund: %+v", a)
		}
	}
	if !foundNet {
		t.Errorf("expected LargeCharge for partially refunded $600 purchase, got %+v", raised2.New)
	}
}
