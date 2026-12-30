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
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// TestSinkingFundSpendingWaitsForPaymentDayAndIgnoresExcluded verifies that a sinking fund is not
// drained by future-dated or report-excluded expenses, and that when the payment's day arrives
// without any change being saved, Goals, Home, Allocate, and Planning all reflect the drain.
func TestSinkingFundSpendingWaitsForPaymentDayAndIgnoresExcluded(t *testing.T) {
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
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

	if _, err := host.Accounts.Add(ctx, accounts.Draft{
		ID:      "a-chk",
		Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start:   &accounts.Start{Amount: usd(1000_00)},
	}); err != nil {
		t.Fatalf("Accounts.Add: %v", err)
	}
	if _, err := host.Categories.Add(ctx, categories.Draft{ID: "c-car", Name: "Car Repairs", Kind: categories.Spending}); err != nil {
		t.Fatalf("Categories.Add: %v", err)
	}
	if _, err := host.Goals.Add(ctx, goals.Draft{
		ID: "g-car", Name: "Car Repairs", Measure: goals.Money, Currency: "USD",
		Target: ptr(usd(1000_00)), OwnerID: goals.Shared, AccountID: "a-chk", CategoryID: "c-car",
	}); err != nil {
		t.Fatalf("Goals.Add: %v", err)
	}
	if _, err := host.Goals.SetAside(ctx, goals.SetAside{
		ID: "sa-1", GoalID: "g-car", AccountID: "a-chk", Amount: ptr(usd(500_00)), Day: day(2026, 3, 15),
	}); err != nil {
		t.Fatalf("Goals.SetAside: %v", err)
	}

	// Future-dated -$400 expense on Mar 25 must NOT drain the sinking fund on Mar 15.
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-future", AccountID: "a-chk", CategoryID: "c-car", Day: day(2026, 3, 25),
		Amount: ptr(usd(400_00)), ComesIn: false, Payee: "Future Mechanic",
	}); err != nil {
		t.Fatalf("Transactions.Add future: %v", err)
	}
	// Report-excluded -$100 expense on Mar 15 must NOT drain the sinking fund.
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-excl", AccountID: "a-chk", CategoryID: "c-car", Day: day(2026, 3, 15),
		Amount: ptr(usd(100_00)), ComesIn: false, Payee: "Work Reimbursement", LeftOut: true,
	}); err != nil {
		t.Fatalf("Transactions.Add excluded: %v", err)
	}

	dashView := dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileGoals: {}}}

	// On Mar 15: Checking has $900 ($1000 - $100 excluded), sinking fund still has $500, Spendable.Left = $400.
	g15, err := host.Goals.Goal(ctx, "g-car")
	if err != nil {
		t.Fatalf("Goals.Goal Mar 15: %v", err)
	}
	d15, err := host.Dashboard.Page(ctx, dashView)
	if err != nil {
		t.Fatalf("Dashboard.Page Mar 15: %v", err)
	}
	if g15.Have == nil || *g15.Have != usd(500_00) {
		t.Fatalf("Mar 15 Goal.Have = %v, want $500.00", g15.Have)
	}
	if d15.Spendable.Aside.Amount != usd(500_00) || d15.Spendable.Left.Amount != usd(400_00) {
		t.Fatalf("Mar 15 Spendable Aside=%v Left=%v, want $500 / $400", d15.Spendable.Aside.Amount, d15.Spendable.Left.Amount)
	}

	// Advance clock to Mar 25 WITHOUT saving any change.
	now = time.Date(2026, 3, 25, 12, 0, 0, 0, time.UTC)

	g25, err := host.Goals.Goal(ctx, "g-car")
	if err != nil {
		t.Fatalf("Goals.Goal Mar 25: %v", err)
	}
	d25, err := host.Dashboard.Page(ctx, dashView)
	if err != nil {
		t.Fatalf("Dashboard.Page Mar 25: %v", err)
	}
	alloc25, err := host.Allocation.Plan(ctx, allocation.Ask{FromAccountID: "a-chk"})
	if err != nil {
		t.Fatalf("Allocation.Plan Mar 25: %v", err)
	}
	// On Mar 25: Checking has $500 ($1000 - $100 excluded - $400 future), sinking fund has $100, Spendable.Left = $400.
	if g25.Have == nil || *g25.Have != usd(100_00) {
		t.Fatalf("Mar 25 Goal.Have = %v, want $100.00", g25.Have)
	}
	if d25.Spendable.Aside.Amount != usd(100_00) || d25.Spendable.Left.Amount != usd(400_00) {
		t.Fatalf("Mar 25 Spendable Aside=%v Left=%v, want $100 / $400", d25.Spendable.Aside.Amount, d25.Spendable.Left.Amount)
	}
	if alloc25.Source.Free != usd(400_00) {
		t.Fatalf("Mar 25 Allocation.Source.Free = %v, want $400.00", alloc25.Source.Free)
	}

	// TakeOut on Mar 25 must respect the effective $100 balance (reject $200, allow $50, undo cleanly).
	if _, err := host.Goals.TakeOut(ctx, goals.TakeOut{
		ID: "to-too-much", GoalID: "g-car", AccountID: "a-chk", Amount: ptr(usd(200_00)),
	}); err == nil {
		t.Fatalf("TakeOut $200 on Mar 25 succeeded, want ProblemHasLess (only $100 left)")
	}
	rec, err := host.Goals.TakeOut(ctx, goals.TakeOut{
		ID: "to-ok", GoalID: "g-car", AccountID: "a-chk", Amount: ptr(usd(50_00)),
	})
	if err != nil {
		t.Fatalf("TakeOut $50 on Mar 25: %v", err)
	}
	gAfterTake, err := host.Goals.Goal(ctx, "g-car")
	if err != nil || gAfterTake.Have == nil || *gAfterTake.Have != usd(50_00) {
		t.Fatalf("after TakeOut $50: Have=%v err=%v, want $50.00", gAfterTake.Have, err)
	}
	if _, err := host.Kernel.Undo(ctx, rec); err != nil {
		t.Fatalf("Undo TakeOut: %v", err)
	}
	gUndone, err := host.Goals.Goal(ctx, "g-car")
	if err != nil || gUndone.Have == nil || *gUndone.Have != usd(100_00) {
		t.Fatalf("after Undo TakeOut: Have=%v err=%v, want $100.00", gUndone.Have, err)
	}
}
