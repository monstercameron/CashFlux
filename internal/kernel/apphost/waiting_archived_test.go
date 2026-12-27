// SPDX-License-Identifier: MIT

package apphost

import (
	"io"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func newArchivedWaitingHost(t *testing.T, now time.Time) *Host {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	app.SetClock(func() time.Time { return now })
	dev := new(household.Memory)
	host, err := New(app, Options{Device: dev, Settings: device.New(app, device.Options{})})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	ctx := t.Context()
	if _, err := host.Household.AddPerson(ctx, household.PersonDraft{ID: "m1", Name: "Alice", Role: domain.RoleOwner}); err != nil {
		t.Fatal(err)
	}
	_ = dev.Choose("m1")
	cardAPR := 20.0 // float: percentage for accountedit.Details.APR
	for _, draft := range []accounts.Draft{
		{
			ID:      "a-chk",
			Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
			Start:   &accounts.Start{Amount: money.New(2000_00, "USD")},
		},
		{
			ID:      "a-sav",
			Details: accountedit.Details{Name: "Savings", Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID},
			Start:   &accounts.Start{Amount: money.New(1000_00, "USD")},
		},
		{
			ID: "a-card",
			Details: accountedit.Details{
				Name: "Card", Type: domain.TypeCreditCard, Currency: "USD", OwnerID: domain.GroupOwnerID,
				APR: &cardAPR,
			},
			Start: &accounts.Start{Amount: money.New(500_00, "USD"), Owed: true},
		},
		{
			ID:      "a-spare",
			Details: accountedit.Details{Name: "Spare", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		},
	} {
		if _, err := host.Accounts.Add(ctx, draft); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := host.Accounts.AddSweepRule(ctx, accounts.SweepDraft{
		ID: "sw-1", FromAccountID: "a-chk", ToAccountID: "a-spare", Keep: money.New(1000_00, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	return host
}

func shareToAccount(t *testing.T, host *Host, shareID, fromID, destID string, minor int64) {
	t.Helper()
	ctx := t.Context()
	amt := money.New(minor, "USD")
	p0, err := host.Allocation.Plan(ctx, allocation.Ask{Amount: &amt, FromAccountID: fromID})
	if err != nil {
		t.Fatal(err)
	}
	var placeID string
	for _, pl := range p0.Places {
		if pl.RecordID == destID {
			placeID = pl.ID
		}
	}
	if placeID == "" {
		t.Fatalf("destination %s not found in Allocation.Plan.Places", destID)
	}
	ask := allocation.Ask{Amount: &amt, FromAccountID: fromID, Fixed: map[string]money.Money{placeID: amt}}
	p1, err := host.Allocation.Plan(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Allocation.Share(ctx, allocation.Share{ID: shareID, Ask: ask, Stamp: p1.Stamp}); err != nil {
		t.Fatal(err)
	}
}

func TestArchivedAccountWaitingTransferIgnoredEverywhereAndRestoredOnUnarchive(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 15, 18, 0, 0, 0, time.FixedZone("EDT", -4*3600))
	host := newArchivedWaitingHost(t, now)

	// Share $200 from Checking to Savings and $150 from Checking to Card.
	shareToAccount(t, host, "sh-sav", "a-chk", "a-sav", 200_00)
	shareToAccount(t, host, "sh-card", "a-chk", "a-card", 150_00)

	// Archive both Savings and Card.
	if _, err := host.Accounts.SetArchived(ctx, "a-sav", true); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Accounts.SetArchived(ctx, "a-card", true); err != nil {
		t.Fatal(err)
	}

	home, err := host.Dashboard.Page(ctx, dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	if home.Spendable.Planned.Amount.Amount != 0 || home.Spendable.Left.Amount.Amount != 2000_00 {
		t.Errorf("Dashboard Spendable after archive: Planned=%v Left=%v, want 0 and 200000", home.Spendable.Planned.Amount, home.Spendable.Left.Amount)
	}
	alloc, err := host.Allocation.Plan(ctx, allocation.Ask{})
	if err != nil {
		t.Fatal(err)
	}
	if alloc.Spendable.Amount != 2000_00 || len(alloc.Waiting) != 0 {
		t.Errorf("Allocation after archive: Spendable=%v Waiting=%d, want 200000 and 0", alloc.Spendable, len(alloc.Waiting))
	}
	sweeps, err := host.Accounts.Sweeps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(sweeps.Suggestions) != 1 || sweeps.Suggestions[0].Reserved.Amount != 0 {
		t.Errorf("Sweeps after archive: %+v, want Reserved=0", sweeps.Suggestions)
	}
	buy, err := host.Planning.Purchase(ctx, planning.PurchaseTry{Price: "2000"})
	if err != nil {
		t.Fatal(err)
	}
	if buy.State != planning.PurchaseFits || buy.Free.Amount.Amount != 2000_00 {
		t.Errorf("Planning.Purchase($2000) after archive: State=%v Free=%v, want fits and 200000", buy.State, buy.Free.Amount)
	}
	facts, err := host.Assistant.Answer(ctx, "what can we spend")
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) == 0 || facts[0].Amount.Amount != 2000_00 {
		t.Errorf("Assistant spendable after archive: %+v, want 200000", facts)
	}
	checkUnarchiveAndArchivedSource(t, host)
}

func checkUnarchiveAndArchivedSource(t *testing.T, host *Host) {
	t.Helper()
	ctx := t.Context()
	// Unarchiving Card brings its $150 waiting transfer back everywhere.
	if _, err := host.Accounts.SetArchived(ctx, "a-card", false); err != nil {
		t.Fatal(err)
	}
	homeBack, err := host.Dashboard.Page(ctx, dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	allocBack, err := host.Allocation.Plan(ctx, allocation.Ask{})
	if err != nil {
		t.Fatal(err)
	}
	sweepsBack, err := host.Accounts.Sweeps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if homeBack.Spendable.Planned.Amount.Amount != 150_00 || homeBack.Spendable.Left.Amount.Amount != 1850_00 {
		t.Errorf("Dashboard after unarchiving Card: Planned=%v Left=%v, want 15000 and 185000", homeBack.Spendable.Planned.Amount, homeBack.Spendable.Left.Amount)
	}
	if len(allocBack.Waiting) != 1 || allocBack.Spendable.Amount != 1850_00 {
		t.Errorf("Allocation after unarchiving Card: Waiting=%d Spendable=%v, want 1 and 185000", len(allocBack.Waiting), allocBack.Spendable)
	}
	if len(sweepsBack.Suggestions) != 1 || sweepsBack.Suggestions[0].Reserved.Amount != 150_00 {
		t.Errorf("Sweeps after unarchiving Card: %+v, want Reserved=15000", sweepsBack.Suggestions)
	}

	// Archiving the source account hides the waiting transfer too and restores Card's full debt owed.
	if _, err := host.Accounts.SetArchived(ctx, "a-chk", true); err != nil {
		t.Fatal(err)
	}
	allocSrcArch, err := host.Allocation.Plan(ctx, allocation.Ask{})
	if err != nil {
		t.Fatal(err)
	}
	if len(allocSrcArch.Waiting) != 0 {
		t.Errorf("Allocation after archiving source Checking: Waiting=%d, want 0", len(allocSrcArch.Waiting))
	}
	for _, pl := range allocSrcArch.Places {
		if pl.RecordID == "a-card" && (pl.Lacks == nil || pl.Lacks.Amount != 500_00) {
			t.Errorf("Card Lacks after archiving source Checking = %v, want 50000", pl.Lacks)
		}
	}
}

func newMutableClockWaitingHost(t *testing.T, clock func() time.Time) *Host {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(clock)
	dev := new(household.Memory)
	host, err := New(app, Options{Device: dev, Settings: device.New(app, device.Options{})})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := host.Household.AddPerson(ctx, household.PersonDraft{ID: "m1", Name: "Alice", Role: domain.RoleOwner}); err != nil {
		t.Fatal(err)
	}
	_ = dev.Choose("m1")
	cardAPR := 20.0 // float: percentage for accountedit.Details.APR
	for _, draft := range []accounts.Draft{
		{
			ID:      "a-chk",
			Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
			Start:   &accounts.Start{Amount: money.New(2000_00, "USD")},
		},
		{
			ID:      "a-card",
			Details: accountedit.Details{Name: "Card", Type: domain.TypeCreditCard, Currency: "USD", OwnerID: domain.GroupOwnerID, APR: &cardAPR},
			Start:   &accounts.Start{Amount: money.New(1000_00, "USD"), Owed: true},
		},
	} {
		if _, err := host.Accounts.Add(ctx, draft); err != nil {
			t.Fatal(err)
		}
	}
	return host
}

func TestWaitingTransferFutureSettlesOnItsDayAndMakeTransferSettlesAndReverts(t *testing.T) {
	ctx := t.Context()
	curNow := time.Date(2026, time.March, 15, 12, 0, 0, 0, time.UTC)
	host := newMutableClockWaitingHost(t, func() time.Time { return curNow })
	shareToAccount(t, host, "sh-fut", "a-chk", "a-card", 500_00)

	// Future transfer dated March 25 must NOT settle the waiting transfer on March 15.
	if _, err := host.Accounts.Transfer(ctx, accounts.Transfer{
		ID: "tr-fut", FromAccountID: "a-chk", ToAccountID: "a-card",
		Amount: money.New(500_00, "USD"), Day: time.Date(2026, time.March, 25, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	home15, err := host.Dashboard.Page(ctx, dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	alloc15, err := host.Allocation.Plan(ctx, allocation.Ask{FromAccountID: "a-chk"})
	if err != nil {
		t.Fatal(err)
	}
	if len(alloc15.Waiting) != 1 || home15.Spendable.Planned.Amount.Amount != 500_00 || home15.Spendable.Left.Amount.Amount != 1500_00 {
		t.Fatalf("Mar 15 with future transfer: Waiting=%d Planned=%v Left=%v, want 1 / 50000 / 150000",
			len(alloc15.Waiting), home15.Spendable.Planned.Amount, home15.Spendable.Left.Amount)
	}

	// On March 25 (with no write!), the transfer settles the waiting transfer automatically.
	curNow = time.Date(2026, time.March, 25, 12, 0, 0, 0, time.UTC)
	home25, err := host.Dashboard.Page(ctx, dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	alloc25, err := host.Allocation.Plan(ctx, allocation.Ask{FromAccountID: "a-chk"})
	if err != nil {
		t.Fatal(err)
	}
	if len(alloc25.Waiting) != 0 || home25.Spendable.Planned.Amount.Amount != 0 || home25.Spendable.Left.Amount.Amount != 1500_00 {
		t.Fatalf("Mar 25 on transfer day: Waiting=%d Planned=%v Left=%v, want 0 / 0 / 150000",
			len(alloc25.Waiting), home25.Spendable.Planned.Amount, home25.Spendable.Left.Amount)
	}
}

func TestWaitingTransferSettledByMakeTransferAndRestoredByEndTransfer(t *testing.T) {
	ctx := t.Context()
	curNow := time.Date(2026, time.March, 15, 12, 0, 0, 0, time.UTC)
	today := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	host := newMutableClockWaitingHost(t, func() time.Time { return curNow })
	_, _ = host.Categories.Add(ctx, categories.Draft{ID: "c-misc", Name: "Misc", Kind: categories.Spending})
	_, _ = host.Categories.Add(ctx, categories.Draft{ID: "c-in", Name: "In", Kind: categories.Income})
	shareToAccount(t, host, "sh-pair", "a-chk", "a-card", 500_00)

	amt := money.New(500_00, "USD")
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-out", AccountID: "a-chk", CategoryID: "c-misc", Day: today, Amount: &amt, Payee: "Visa Payment",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-in", AccountID: "a-card", CategoryID: "c-in", Day: today, Amount: &amt, ComesIn: true, Payee: "Payment",
	}); err != nil {
		t.Fatal(err)
	}
	refs, err := host.Transactions.Refs(ctx, []string{"t-out", "t-in"})
	if err != nil || len(refs) != 2 {
		t.Fatalf("Refs: %v, %v", refs, err)
	}
	if _, err := host.Transactions.MakeTransfer(ctx, transactions.Pairing{Transaction: refs[0], Other: &refs[1]}); err != nil {
		t.Fatal(err)
	}
	allocPaired, err := host.Allocation.Plan(ctx, allocation.Ask{FromAccountID: "a-chk"})
	if err != nil {
		t.Fatal(err)
	}
	homePaired, err := host.Dashboard.Page(ctx, dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	if len(allocPaired.Waiting) != 0 || homePaired.Spendable.Planned.Amount.Amount != 0 || homePaired.Spendable.Left.Amount.Amount != 1500_00 {
		t.Fatalf("after MakeTransfer: Waiting=%d Planned=%v Left=%v, want 0 / 0 / 150000",
			len(allocPaired.Waiting), homePaired.Spendable.Planned.Amount, homePaired.Spendable.Left.Amount)
	}

	// Ending the transfer brings the waiting transfer back.
	refsAfter, err := host.Transactions.Refs(ctx, []string{"t-out"})
	if err != nil || len(refsAfter) != 1 {
		t.Fatalf("Refs after MakeTransfer: %v, %v", refsAfter, err)
	}
	if _, err := host.Transactions.EndTransfer(ctx, refsAfter[0]); err != nil {
		t.Fatal(err)
	}
	allocEnded, err := host.Allocation.Plan(ctx, allocation.Ask{FromAccountID: "a-chk"})
	if err != nil {
		t.Fatal(err)
	}
	if len(allocEnded.Waiting) != 1 {
		t.Fatalf("after EndTransfer: Waiting=%d, want 1", len(allocEnded.Waiting))
	}
}
