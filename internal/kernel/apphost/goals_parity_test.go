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
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

type paritySettingsHost struct{ settings.Host }

func (*paritySettingsHost) Service(context.Context) (settings.Service, error)       { return settings.Service{}, nil }
func (*paritySettingsHost) SyncStatus(context.Context) (settings.SyncStatus, error) { return settings.SyncStatus{}, nil }
func (*paritySettingsHost) LockStatus(context.Context) (settings.LockStatus, error) { return settings.LockStatus{}, nil }
func (*paritySettingsHost) Books(context.Context) (settings.Books, error)           { return settings.Books{}, nil }
func (*paritySettingsHost) Outside(context.Context) (settings.Permission, error)    { return settings.PermissionRefused, nil }
func (*paritySettingsHost) Ask(context.Context, string) (string, error)             { return "", nil }
func (*paritySettingsHost) Guard(settings.Guard)                                    {}

// TestGoalsParityAcrossGoalsPageHomeAndWins checks that pace (OnTrack/Behind), Reached, Percent
// and Missing currencies on Home (Dashboard.Goals) and in Notifications.Wins match Goals.Page.
func TestGoalsParityAcrossGoalsPageHomeAndWins(t *testing.T) {
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	app.SetClock(func() time.Time { return now })
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
	host, err := apphost.New(app, apphost.Options{Device: new(household.Memory), Settings: &paritySettingsHost{}})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	ctx := context.Background()
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	ptr := func(m money.Money) *money.Money { return &m }
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

	for _, a := range []accounts.Draft{
		{ID: "a-chk", Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID}, Start: &accounts.Start{Amount: usd(5000_00)}},
		{ID: "a-chf", Details: accountedit.Details{Name: "Swiss", Type: domain.TypeSavings, Currency: "CHF", OwnerID: domain.GroupOwnerID}, Start: &accounts.Start{Amount: money.New(2000_00, "CHF")}},
	} {
		if _, err := host.Accounts.Add(ctx, a); err != nil {
			t.Fatalf("Accounts.Add %s: %v", a.ID, err)
		}
	}
	for _, c := range []categories.Draft{
		{ID: "c-sal", Name: "Salary", Kind: categories.Income},
		{ID: "c-groc", Name: "Groceries", Kind: categories.Spending},
	} {
		if _, err := host.Categories.Add(ctx, c); err != nil {
			t.Fatalf("Categories.Add %s: %v", c.ID, err)
		}
	}
	// Prior whole month Feb: household overspends -$500/mo.
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-feb-in", AccountID: "a-chk", CategoryID: "c-sal", Day: day(2026, 2, 1),
		Amount: ptr(usd(2000_00)), ComesIn: true, Payee: "Job",
	}); err != nil {
		t.Fatalf("Add income: %v", err)
	}
	if _, err := host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-feb-out", AccountID: "a-chk", CategoryID: "c-groc", Day: day(2026, 2, 10),
		Amount: ptr(usd(2500_00)), ComesIn: false, Payee: "Food",
	}); err != nil {
		t.Fatalf("Add expense: %v", err)
	}

	if _, err := host.Goals.Add(ctx, goals.Draft{
		ID: "g-impossible", Name: "House", Measure: goals.Money, Currency: "USD",
		Target: ptr(usd(12000_00)), Day: day(2026, 9, 30), OwnerID: goals.Shared, AccountID: "a-chk",
	}); err != nil {
		t.Fatalf("Add g-impossible: %v", err)
	}
	if _, err := host.Settings.SetRate(ctx, settings.RateEdit{
		RateDraft: settings.RateDraft{Code: "CHF", Worth: "1.1", Day: day(2026, 3, 15)},
	}); err != nil {
		t.Fatalf("SetRate CHF: %v", err)
	}
	if _, err := host.Goals.Add(ctx, goals.Draft{
		ID: "g-chf", Name: "Geneva", Measure: goals.Money, Currency: "CHF",
		Target: ptr(money.New(1000_00, "CHF")), OwnerID: goals.Shared, AccountID: "a-chf",
	}); err != nil {
		t.Fatalf("Add g-chf: %v", err)
	}
	if _, err := host.Goals.SetAside(ctx, goals.SetAside{
		ID: "sa-chf", GoalID: "g-chf", AccountID: "a-chf", Amount: ptr(money.New(1000_00, "CHF")), Day: day(2026, 3, 15),
	}); err != nil {
		t.Fatalf("SetAside CHF: %v", err)
	}
	cur, err := host.Settings.Currencies(ctx)
	if err != nil {
		t.Fatalf("Currencies: %v", err)
	}
	for _, r := range cur.Rates {
		if r.Code == "CHF" {
			if _, err := host.Settings.RemoveRate(ctx, "CHF", r.Stamp); err != nil {
				t.Fatalf("RemoveRate CHF: %v", err)
			}
		}
	}

	gp, err := host.Goals.Page(ctx, goals.View{})
	if err != nil {
		t.Fatalf("Goals.Page: %v", err)
	}
	dp, err := host.Dashboard.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileGoals: {}}})
	if err != nil {
		t.Fatalf("Dashboard.Page: %v", err)
	}
	wins, err := host.Notifications.Wins(ctx)
	if err != nil {
		t.Fatalf("Notifications.Wins: %v", err)
	}

	byID := map[string]goals.Row{}
	for _, grp := range gp.Groups {
		for _, r := range grp.Rows {
			byID[r.ID] = r
		}
	}
	if byID["g-impossible"].Standing != goals.Behind || byID["g-chf"].Standing != goals.Unknown {
		t.Fatalf("unexpected Goals.Page standings: impossible=%s chf=%s", byID["g-impossible"].Standing, byID["g-chf"].Standing)
	}
	if dp.Tiles.Goals.Counted != 1 || dp.Tiles.Goals.OnTrack != 0 || !slices.Equal(dp.Tiles.Goals.UnknownCurrencies, []string{"CHF"}) {
		t.Fatalf("Dashboard.Goals summary mismatch: %+v", dp.Tiles.Goals)
	}
	for _, r := range dp.Tiles.Goals.Rows {
		want := byID[r.ID]
		if r.ID == "g-impossible" && (r.OnTrack || r.Unknown || r.Percent != want.Percent) {
			t.Errorf("g-impossible Home=%+v Goals=%+v", r, want)
		}
		if r.ID == "g-chf" && (!r.Unknown || r.Reached || r.OnTrack || r.Percent != 0) {
			t.Errorf("g-chf Home=%+v Goals=%+v", r, want)
		}
	}
	if slices.ContainsFunc(wins, func(w notifications.Win) bool { return w.GoalID == "g-chf" }) {
		t.Errorf("Notifications.Wins celebrated unrated goal g-chf: %+v", wins)
	}
}
