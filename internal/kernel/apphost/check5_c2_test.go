// SPDX-License-Identifier: MIT

package apphost_test

import (
	"context"
	"io"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

type c52SettingsHost struct{ settings.Host }

func (*c52SettingsHost) Service(context.Context) (settings.Service, error) {
	return settings.Service{}, nil
}
func (*c52SettingsHost) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{}, nil
}
func (*c52SettingsHost) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{}, nil
}
func (*c52SettingsHost) Books(context.Context) (settings.Books, error) { return settings.Books{}, nil }
func (*c52SettingsHost) Outside(context.Context) (settings.Permission, error) {
	return settings.PermissionRefused, nil
}
func (*c52SettingsHost) Ask(context.Context, string) (string, error) { return "", nil }
func (*c52SettingsHost) Guard(settings.Guard)                        {}

type c52Env struct {
	t      *testing.T
	ctx    context.Context
	app    *appstate.App
	device *household.Memory
	host   *apphost.Host
	now    time.Time
}

func newC52Env(t *testing.T, now time.Time) *c52Env {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	dev := new(household.Memory)
	env := &c52Env{t: t, ctx: context.Background(), app: app, device: dev, now: now}
	app.SetClock(func() time.Time { return env.now })
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
	h, err := apphost.New(app, apphost.Options{Device: dev, Settings: &c52SettingsHost{}})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	env.host = h
	return env
}

func (e *c52Env) addMember(id, name string) {
	e.t.Helper()
	role := domain.RoleAdmin
	if members, err := e.app.Store().ListMembers(); err == nil && len(members) == 0 {
		role = domain.RoleOwner
	}
	if _, err := e.host.Household.AddPerson(e.ctx, household.PersonDraft{ID: id, Name: name, Role: role}); err != nil {
		e.t.Fatalf("AddPerson(%s): %v", id, err)
	}
}

func (e *c52Env) addAccount(id, name string, typ domain.AccountType, cur string, opening int64, ownerID string, owed bool) {
	e.t.Helper()
	if ownerID == "" {
		ownerID = domain.GroupOwnerID
	}
	start := money.New(opening, cur)
	if _, err := e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID:      id,
		Details: accountedit.Details{Name: name, Type: typ, Currency: cur, OwnerID: ownerID},
		Start:   &accounts.Start{Amount: start, Owed: owed},
	}); err != nil {
		e.t.Fatalf("Accounts.Add(%s): %v", id, err)
	}
}

func (e *c52Env) addCategory(id, name string, kind categories.Kind) {
	e.t.Helper()
	if _, err := e.host.Categories.Add(e.ctx, categories.Draft{ID: id, Name: name, Kind: kind}); err != nil {
		e.t.Fatalf("Categories.Add(%s): %v", id, err)
	}
}

func (e *c52Env) addTxn(d transactions.Draft) {
	e.t.Helper()
	if _, err := e.host.Transactions.Add(e.ctx, d); err != nil {
		e.t.Fatalf("Transactions.Add(%s): %v", d.ID, err)
	}
}

func c52Day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func c52Money(minor int64, cur string) *money.Money {
	m := money.New(minor, cur)
	return &m
}

func TestHouseholdPageUsesSoloAccountOwnershipForFlows(t *testing.T) {
	now := c52Day(2026, 10, 15)
	env := newC52Env(t, now)

	env.addMember("m-alice", "Alice")
	env.addMember("m-bob", "Bob")
	env.addAccount("a-alice", "Alice Checking", domain.TypeChecking, "USD", 1000_00, "m-alice", false)
	env.addAccount("a-alice-old", "Alice Old", domain.TypeChecking, "USD", 500_00, "m-alice", false)
	env.addAccount("a-shared", "Joint Checking", domain.TypeChecking, "USD", 1000_00, domain.GroupOwnerID, false)
	env.addCategory("c-groc", "Groceries", categories.Spending)

	// Unassigned expenses on Alice's solo active and archived accounts count as Alice's.
	env.addTxn(transactions.Draft{
		ID: "t-1", AccountID: "a-alice", Day: c52Day(2026, 10, 5),
		Payee: "Market", Amount: c52Money(200_00, "USD"), CategoryID: "c-groc",
	})
	env.addTxn(transactions.Draft{
		ID: "t-2", AccountID: "a-alice-old", Day: c52Day(2026, 10, 6),
		Payee: "Bakery", Amount: c52Money(50_00, "USD"), CategoryID: "c-groc",
	})
	if _, err := env.host.Accounts.SetArchived(env.ctx, "a-alice-old", true); err != nil {
		t.Fatalf("SetArchived: %v", err)
	}
	// Unassigned expense on Joint Checking stays unassigned.
	env.addTxn(transactions.Draft{
		ID: "t-3", AccountID: "a-shared", Day: c52Day(2026, 10, 7),
		Payee: "Utility", Amount: c52Money(75_00, "USD"), CategoryID: "c-groc",
	})

	wantAlice := money.New(250_00, "USD")

	rep, err := env.host.Reports.Page(env.ctx, reports.View{
		Time: reports.Time{Kind: reports.Month, From: c52Day(2026, 10, 1)},
		By:   reports.ByMember,
	})
	if err != nil {
		t.Fatalf("Reports.Page: %v", err)
	}
	var repAlice money.Money
	for _, line := range rep.Went.Lines {
		if line.Name == "Alice" {
			repAlice = line.Amount
		}
	}
	if repAlice != wantAlice {
		t.Fatalf("Reports(ByMember) Alice = %v, want %v", repAlice, wantAlice)
	}

	homeAlice, err := env.host.Dashboard.Page(env.ctx, dashboard.View{
		MemberID: "m-alice",
		Tiles:    map[string]widgetcfg.Config{dashboard.TileMonth: {}},
	})
	if err != nil {
		t.Fatalf("Dashboard.Page(m-alice): %v", err)
	}
	if homeAlice.Tiles.Month.Spending.Amount != wantAlice {
		t.Fatalf("Home(m-alice) spending = %v, want %v", homeAlice.Tiles.Month.Spending.Amount, wantAlice)
	}

	hh, err := env.host.Household.Page(env.ctx, household.View{})
	if err != nil {
		t.Fatalf("Household.Page: %v", err)
	}
	var hhAlice money.Money
	for _, p := range hh.People {
		if p.ID == "m-alice" && p.Month.Spent != nil {
			hhAlice = p.Month.Spent.Amount
		}
	}
	if hhAlice != wantAlice {
		t.Errorf("Household.Page Alice Month.Spent = %v, want %v", hhAlice, wantAlice)
	}
	if hh.Unassigned == nil || hh.Unassigned.Count != 1 || hh.Unassigned.Flow.Spent == nil || hh.Unassigned.Flow.Spent.Amount != money.New(75_00, "USD") {
		t.Errorf("Household.Page Unassigned = %+v, want 1 txn ($75.00)", hh.Unassigned)
	}
	det, err := env.host.Household.Open(env.ctx, "m-alice")
	if err != nil {
		t.Fatalf("Household.Open(m-alice): %v", err)
	}
	if det.Person == nil || det.Person.Month.Spent == nil || det.Person.Month.Spent.Amount != wantAlice {
		t.Errorf("Household.Open(m-alice) Month.Spent = %+v, want %v", det.Person, wantAlice)
	}
}

func TestCoOwnedAndSharedScopeAccountsAppearInMemberView(t *testing.T) {
	now := c52Day(2026, 10, 15)
	env := newC52Env(t, now)

	env.addMember("m-alice", "Alice")
	env.addMember("m-bob", "Bob")
	env.addMember("m-cleo", "Cleo")

	// (a) Co-owned savings account: OwnerID="m-alice", Shares 60% Alice / 40% Bob.
	start := money.New(10000_00, "USD")
	if _, err := env.host.Accounts.Add(env.ctx, accounts.Draft{
		ID: "a-co",
		Details: accountedit.Details{
			Name: "Co-owned Savings", Type: domain.TypeSavings, Currency: "USD",
			OwnerID: "m-alice", Shares: map[string]int{"m-alice": 60, "m-bob": 40},
		},
		Start: &accounts.Start{Amount: start},
	}); err != nil {
		t.Fatalf("Accounts.Add co-owned: %v", err)
	}

	// Household still divides by shares: Bob gets $4,000, Alice gets $6,000, Cleo gets $0.
	hh, err := env.host.Household.Page(env.ctx, household.View{})
	if err != nil {
		t.Fatalf("Household.Page: %v", err)
	}
	worthBy := map[string]money.Money{}
	for _, p := range hh.People {
		worthBy[p.ID] = p.Worth.Amount
	}
	if worthBy["m-alice"] != money.New(6000_00, "USD") || worthBy["m-bob"] != money.New(4000_00, "USD") || worthBy["m-cleo"] != money.New(0, "USD") {
		t.Fatalf("Household.Page worths = %v, want alice=$6000 bob=$4000 cleo=$0", worthBy)
	}

	// Bob sees the whole $10,000 account on Accounts, Home, Studio, Allocate, and Household.Open.
	apBob, err := env.host.Accounts.Page(env.ctx, accounts.View{MemberID: "m-bob"})
	if err != nil {
		t.Fatalf("Accounts.Page(m-bob): %v", err)
	}
	if apBob.Accounts != 1 || apBob.Opening.Owned.Amount != start {
		t.Errorf("Accounts.Page(m-bob): Accounts=%d Owned=%v, want 1 and %v", apBob.Accounts, apBob.Opening.Owned.Amount, start)
	}
	homeBob, err := env.host.Dashboard.Page(env.ctx, dashboard.View{
		MemberID: "m-bob",
		Tiles:    map[string]widgetcfg.Config{dashboard.TileAccounts: {}, dashboard.TileWorth: {}},
	})
	if err != nil {
		t.Fatalf("Dashboard.Page(m-bob): %v", err)
	}
	if homeBob.Tiles.Accounts.Total != 1 || homeBob.Tiles.Worth.Net.Amount != start {
		t.Errorf("Dashboard(m-bob): Accounts=%d Net=%v, want 1 and %v", homeBob.Tiles.Accounts.Total, homeBob.Tiles.Worth.Net.Amount, start)
	}
	stBob, err := env.host.Studio.Preview(env.ctx, studio.Draft{
		ID: "tile-bob-nw", Title: "Bob Net Worth", Kind: studio.Figure, Lines: []studio.Line{{Formula: "net_worth"}},
	}, studio.View{MemberID: "m-bob"})
	if err != nil {
		t.Fatalf("Studio.Preview(m-bob): %v", err)
	}
	if len(stBob.Lines) == 0 || stBob.Lines[0].Value.Money != start {
		t.Errorf("Studio(m-bob) net_worth = %+v, want %v", stBob.Lines, start)
	}
	allocBob, err := env.host.Allocation.Plan(env.ctx, allocation.Ask{MemberID: "m-bob"})
	if err != nil {
		t.Fatalf("Allocation.Plan(m-bob): %v", err)
	}
	if len(allocBob.Sources) != 1 || allocBob.Sources[0].AccountID != "a-co" {
		t.Errorf("Allocation.Plan(m-bob).Sources = %+v, want [a-co]", allocBob.Sources)
	}
	hhBob, err := env.host.Household.Open(env.ctx, "m-bob")
	if err != nil {
		t.Fatalf("Household.Open(m-bob): %v", err)
	}
	if hhBob.Person.Accounts+hhBob.Person.SharedAccounts != apBob.Accounts {
		t.Errorf("Household.Open(m-bob) Accounts(%d)+SharedAccounts(%d) != Accounts.Page(%d)",
			hhBob.Person.Accounts, hhBob.Person.SharedAccounts, apBob.Accounts)
	}

	// Cleo owns no part of a-co, so Cleo sees 0 accounts.
	apCleo, err := env.host.Accounts.Page(env.ctx, accounts.View{MemberID: "m-cleo"})
	if err != nil {
		t.Fatalf("Accounts.Page(m-cleo): %v", err)
	}
	homeCleo, err := env.host.Dashboard.Page(env.ctx, dashboard.View{
		MemberID: "m-cleo",
		Tiles:    map[string]widgetcfg.Config{dashboard.TileAccounts: {}},
	})
	if err != nil {
		t.Fatalf("Dashboard.Page(m-cleo): %v", err)
	}
	if apCleo.Accounts != 0 || homeCleo.Tiles.Accounts.Total != 0 {
		t.Errorf("Cleo should not see Alice+Bob co-owned account: Accounts=%d Dashboard=%d", apCleo.Accounts, homeCleo.Tiles.Accounts.Total)
	}

	// (b) Legacy/shared account with OwnerID="m-alice" and Scope=ScopeShared appears for everyone.
	if _, err := env.host.Kernel.Do(env.ctx, kernel.Command{
		Name:  "test.putLegacySharedAccount",
		Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Accounts, domain.Account{
				ID: "a-legacy-shared", Name: "Alice Shared", Type: domain.TypeChecking, Class: domain.ClassAsset,
				Currency: "USD", OpeningBalance: money.New(500_00, "USD"), OwnerID: "m-alice", Scope: domain.ScopeShared,
			})
		},
	}); err != nil {
		t.Fatalf("Put legacy shared account: %v", err)
	}
	apBob2, err := env.host.Accounts.Page(env.ctx, accounts.View{MemberID: "m-bob"})
	if err != nil {
		t.Fatalf("Accounts.Page(m-bob) with ScopeShared: %v", err)
	}
	homeBob2, err := env.host.Dashboard.Page(env.ctx, dashboard.View{
		MemberID: "m-bob",
		Tiles:    map[string]widgetcfg.Config{dashboard.TileAccounts: {}},
	})
	if err != nil {
		t.Fatalf("Dashboard.Page(m-bob) with ScopeShared: %v", err)
	}
	if apBob2.Accounts != 2 || homeBob2.Tiles.Accounts.Total != 2 {
		t.Errorf("Bob should see both co-owned and ScopeShared accounts: Accounts=%d Dashboard=%d", apBob2.Accounts, homeBob2.Tiles.Accounts.Total)
	}
	apCleo2, err := env.host.Accounts.Page(env.ctx, accounts.View{MemberID: "m-cleo"})
	if err != nil {
		t.Fatalf("Accounts.Page(m-cleo) with ScopeShared: %v", err)
	}
	if apCleo2.Accounts != 1 {
		t.Errorf("Cleo should see the ScopeShared account only: Accounts=%d, want 1", apCleo2.Accounts)
	}
}

func TestDashboardRecentAndReviewMatchMemberOwnership(t *testing.T) {
	now := c52Day(2026, 10, 15)
	env := newC52Env(t, now)

	env.addMember("m-alice", "Alice")
	env.addMember("m-bob", "Bob")
	env.addAccount("a-alice-old", "Alice Old", domain.TypeChecking, "USD", 500_00, "m-alice", false)
	env.addAccount("a-bob", "Bob Checking", domain.TypeChecking, "USD", 1000_00, "m-bob", false)
	env.addAccount("a-shared", "Joint Checking", domain.TypeChecking, "USD", 1000_00, domain.GroupOwnerID, false)
	env.addCategory("c-groc", "Groceries", categories.Spending)
	env.addCategory("c-coffee", "Coffee", categories.Spending)

	// 1. $80 on Joint Checking explicitly assigned to Bob (imported, uncategorized -> waits for review for Bob, not Alice).
	// 2. $50 on Bob's personal Checking explicitly assigned to Alice (imported, uncategorized -> waits for review for Alice).
	if _, err := env.host.Kernel.Do(env.ctx, kernel.Command{
		Name: "test.seedImported", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			for _, row := range []domain.Transaction{
				{
					ID: "t-bob-on-joint", AccountID: "a-shared", Date: c52Day(2026, 10, 10),
					Payee: "Bob Lunch", Amount: money.New(-80_00, "USD"), MemberIDs: []string{"m-bob"}, Source: domain.TxnSourceImported,
				},
				{
					ID: "t-alice-on-bob", AccountID: "a-bob", Date: c52Day(2026, 10, 11),
					Payee: "Alice Coffee", Amount: money.New(-50_00, "USD"), MemberIDs: []string{"m-alice"}, Source: domain.TxnSourceImported,
				},
			} {
				if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
					return err
				}
			}
			return nil
		},
	}); err != nil {
		t.Fatalf("seed imported txns: %v", err)
	}
	// 3. $30 unassigned on Alice's archived solo account (counts as Alice's).
	env.addTxn(transactions.Draft{
		ID: "t-alice-arch", AccountID: "a-alice-old", Day: c52Day(2026, 10, 9),
		Payee: "Old Bakery", Amount: c52Money(30_00, "USD"), CategoryID: "c-groc",
	})
	if _, err := env.host.Accounts.SetArchived(env.ctx, "a-alice-old", true); err != nil {
		t.Fatalf("SetArchived: %v", err)
	}
	// 4. Split on Joint Checking: $60 Bob (Groceries), $20 Alice (Coffee).
	env.addTxn(transactions.Draft{
		ID: "t-split", AccountID: "a-shared", Day: c52Day(2026, 10, 12),
		Payee: "Mixed Store", Amount: c52Money(80_00, "USD"), CategoryID: "c-groc",
	})
	refs, err := env.host.Transactions.Refs(env.ctx, []string{"t-split"})
	if err != nil || len(refs) != 1 {
		t.Fatalf("Refs(t-split): refs=%v err=%v", refs, err)
	}
	if _, err := env.host.Transactions.Split(env.ctx, transactions.Split{
		Ref: refs[0],
		Lines: []transactions.SplitLine{
			{ID: "l1", CategoryID: "c-groc", Amount: c52Money(60_00, "USD"), MemberID: "m-bob"},
			{ID: "l2", CategoryID: "c-coffee", Amount: c52Money(20_00, "USD"), MemberID: "m-alice"},
		},
	}); err != nil {
		t.Fatalf("Transactions.Split: %v", err)
	}

	txPage, err := env.host.Transactions.Page(env.ctx, transactions.View{MemberIDs: []string{"m-alice"}})
	if err != nil {
		t.Fatalf("Transactions.Page(m-alice): %v", err)
	}
	wantIDs := []string{"t-split", "t-alice-on-bob", "t-alice-arch"}
	if !slices.Equal(txPage.IDs, wantIDs) {
		t.Fatalf("Transactions.Page(m-alice) IDs = %v, want %v", txPage.IDs, wantIDs)
	}

	home, err := env.host.Dashboard.Page(env.ctx, dashboard.View{
		MemberID: "m-alice",
		Tiles: map[string]widgetcfg.Config{
			dashboard.TileMonth:  {},
			dashboard.TileRecent: {"rows": "10"},
		},
	})
	if err != nil {
		t.Fatalf("Dashboard.Page(m-alice): %v", err)
	}
	if home.Tiles.Month.Spending.Amount != money.New(100_00, "USD") {
		t.Fatalf("Home(m-alice) Month spending = %v, want $100.00", home.Tiles.Month.Spending.Amount)
	}
	gotIDs := make([]string, 0, len(home.Tiles.Recent))
	for _, r := range home.Tiles.Recent {
		gotIDs = append(gotIDs, r.ID)
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Errorf("Dashboard.Page(m-alice).Tiles.Recent = %v, want %v", gotIDs, wantIDs)
	}
	if home.Tiles.Recent[0].Category != "Coffee" {
		t.Errorf("split row category for Alice = %q, want Coffee", home.Tiles.Recent[0].Category)
	}

	// NeedReview for Alice must match Transactions.Page(m-alice) ConcernWaiting (only t-alice-on-bob, not t-bob-on-joint).
	var txWaiting int
	for _, c := range txPage.Concerns {
		if c.Kind == transactions.ConcernWaiting {
			txWaiting = c.Count
		}
	}
	var homeReview int
	for _, n := range home.Needs {
		if n.Kind == dashboard.NeedReview {
			homeReview = n.Count
		}
	}
	if txWaiting != 1 || homeReview != txWaiting {
		t.Errorf("Review count mismatch for Alice: Home NeedReview=%d, Transactions ConcernWaiting=%d (want 1)", homeReview, txWaiting)
	}
}

// ratesAsked is where the app asks for an exchange rate or says that one is missing in what a household is
// worth, for a household without budgets, goals, bills or payments.
func (e *c52Env) ratesAsked() map[string][]string {
	e.t.Helper()
	out := map[string][]string{}
	must := func(what string, err error) {
		e.t.Helper()
		if err != nil {
			e.t.Fatalf("%s: %v", what, err)
		}
	}
	nw, err := e.host.NetWorth.Page(e.ctx, networth.View{Months: 6})
	must("NetWorth.Page", err)
	out["Net worth"], out["Net worth, the chart"], out["Reserve"] = nw.Net.Missing, nw.Missing, nw.Reserve.Missing
	hh, err := e.host.Household.Page(e.ctx, household.View{})
	must("Household.Page", err)
	out["Household"] = hh.Worth.Missing
	home, err := e.host.Dashboard.Page(e.ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileWorth: {"months": "6"}}})
	must("Dashboard.Page", err)
	out["Home"], out["Home, accounts left out"] = home.Tiles.Worth.Net.Missing, home.Tiles.Worth.NoRate
	for _, need := range home.Needs {
		if need.Kind == dashboard.NeedRate {
			out["Home, needs"] = append(out["Home, needs"], need.Name)
		}
	}
	ap, err := e.host.Accounts.Page(e.ctx, accounts.View{})
	must("Accounts.Page", err)
	out["Accounts"] = ap.Opening.Owned.Missing
	for _, c := range ap.Concerns {
		if c.Kind == accounts.NoRate {
			out["Accounts, concerns"] = c.Missing
		}
	}
	chart, err := e.host.Studio.Preview(e.ctx, studio.Draft{
		ID: "worth", Title: "Worth", Kind: studio.Chart, Chart: studio.ChartOf{Over: studio.NetWorth, Months: 6},
	}, studio.View{})
	must("Studio.Preview(chart)", err)
	out["Studio, chart"] = chart.Missing
	year, err := e.host.Planning.Year(e.ctx, "")
	must("Planning.Year", err)
	out["Planning, now"], out["Planning, the year"] = year.Now.Missing, year.Missing
	hp, err := e.host.Health.Page(e.ctx)
	must("Health.Page", err)
	out["Health"] = hp.Missing
	board, err := e.host.Notifications.Alerts(e.ctx, notifications.View{})
	must("Notifications.Alerts", err)
	out["Notifications"] = board.Missing
	set, err := e.host.Settings.Page(e.ctx)
	must("Settings.Page", err)
	for _, alert := range set.Alerts {
		if alert.Kind == settings.AboutMissingRate {
			out["Settings"] = []string{alert.Currency}
		}
	}
	for place, codes := range out {
		if len(codes) == 0 {
			delete(out, place)
		}
	}
	return out
}

// TestARateIsAskedForOnlyWhereItIsNeeded is about an empty account, one that is left out of net worth, and one
// that was emptied some months ago. None has an exchange rate.
func TestARateIsAskedForOnlyWhereItIsNeeded(t *testing.T) {
	env := newC52Env(t, c52Day(2026, 10, 15))
	env.addMember("m-ana", "Ana")
	env.addAccount("a-usd", "Checking", domain.TypeChecking, "USD", 5000_00, "", false)
	env.addAccount("a-bhd", "Empty", domain.TypeSavings, "BHD", 0, "", false)
	if got := env.ratesAsked(); len(got) != 0 {
		t.Errorf("an empty account: asked for %v", got)
	}

	// What is left out of net worth can still run low, so only the alerts need to know what it is worth.
	if _, err := env.host.Accounts.Add(env.ctx, accounts.Draft{
		ID:      "a-chf",
		Details: accountedit.Details{Name: "Left out", Type: domain.TypeSavings, Currency: "CHF", OwnerID: domain.GroupOwnerID, ExcludeNetWorth: true},
		Start:   &accounts.Start{Amount: money.New(500_00, "CHF")},
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := env.ratesAsked(), map[string][]string{"Notifications": {"CHF"}, "Settings": {"CHF"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("an account that is left out: asked for %v, want %v", got, want)
	}
}

// TestAChartNamesTheRateOfMoneyThatIsGone has pounds from July to September. What is about today needs no rate
// for them, and a chart over those months does, like the trend of net worth in Health.
func TestAChartNamesTheRateOfMoneyThatIsGone(t *testing.T) {
	env := newC52Env(t, c52Day(2026, 7, 1))
	env.addMember("m-ana", "Ana")
	env.addAccount("a-usd", "Checking", domain.TypeChecking, "USD", 5000_00, "", false)
	env.addAccount("a-gbp", "Pounds", domain.TypeChecking, "GBP", 300_00, "", false)
	env.now = c52Day(2026, 10, 15)
	if _, err := env.host.Kernel.Do(env.ctx, kernel.Command{Name: "test.spend", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, domain.Transaction{
			ID: "gone", AccountID: "a-gbp", Date: c52Day(2026, 9, 10), Payee: "Hotel", Amount: money.New(-300_00, "GBP"), ExcludeFromReports: true,
		})
	}}); err != nil {
		t.Fatal(err)
	}
	pounds := []string{"GBP"}
	want := map[string][]string{"Health": pounds, "Net worth, the chart": pounds, "Planning, the year": pounds, "Studio, chart": pounds, "Home, accounts left out": {"Pounds"}}
	if got := env.ratesAsked(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked for %v, want %v", got, want)
	}
}
