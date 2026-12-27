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
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

type figSettingsHost struct{ settings.Host }

func (*figSettingsHost) Service(context.Context) (settings.Service, error) {
	return settings.Service{}, nil
}
func (*figSettingsHost) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{}, nil
}
func (*figSettingsHost) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{}, nil
}
func (*figSettingsHost) Books(context.Context) (settings.Books, error) { return settings.Books{}, nil }
func (*figSettingsHost) Outside(context.Context) (settings.Permission, error) {
	return settings.PermissionRefused, nil
}
func (*figSettingsHost) Ask(context.Context, string) (string, error) { return "", nil }
func (*figSettingsHost) Guard(settings.Guard)                        {}

type figEnv struct {
	t    *testing.T
	ctx  context.Context
	app  *appstate.App
	host *apphost.Host
	now  time.Time
}

func newFigEnv(t *testing.T, now time.Time) *figEnv {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	dev := new(household.Memory)
	env := &figEnv{t: t, ctx: context.Background(), app: app, now: now}
	app.SetClock(func() time.Time { return env.now })
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
	h, err := apphost.New(app, apphost.Options{Device: dev, Settings: &figSettingsHost{}})
	if err != nil {
		t.Fatalf("apphost.New: %v", err)
	}
	env.host = h
	return env
}

func figUSD(cents int64) *money.Money               { m := money.New(cents, "USD"); return &m }
func figMoney(minor int64, cur string) *money.Money { m := money.New(minor, cur); return &m }
func figDay(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (e *figEnv) addAccount(id, name string, typ domain.AccountType, cur string, openingMinor int64, ownerID string) {
	e.t.Helper()
	if ownerID == "" {
		ownerID = domain.GroupOwnerID
	}
	var start *accounts.Start
	if openingMinor < 0 {
		start = &accounts.Start{Amount: money.New(-openingMinor, cur), Owed: true}
	} else {
		start = &accounts.Start{Amount: money.New(openingMinor, cur)}
	}
	_, err := e.host.Accounts.Add(e.ctx, accounts.Draft{
		ID:      id,
		Details: accountedit.Details{Name: name, Type: typ, Currency: cur, OwnerID: ownerID},
		Start:   start,
	})
	if err != nil {
		e.t.Fatalf("Accounts.Add(%s): %v", id, err)
	}
}

func (e *figEnv) addCategory(id, name string, kind categories.Kind, parentID string) {
	e.t.Helper()
	_, err := e.host.Categories.Add(e.ctx, categories.Draft{
		ID: id, Name: name, Kind: kind, PartOfID: parentID,
	})
	if err != nil {
		e.t.Fatalf("Categories.Add(%s): %v", id, err)
	}
}

func (e *figEnv) addTxn(d transactions.Draft) {
	e.t.Helper()
	if _, err := e.host.Transactions.Add(e.ctx, d); err != nil {
		e.t.Fatalf("Transactions.Add(%s): %v", d.ID, err)
	}
}

func (e *figEnv) refOf(id string) transactions.Ref {
	e.t.Helper()
	refs, err := e.host.Transactions.Refs(e.ctx, []string{id})
	if err != nil || len(refs) != 1 {
		e.t.Fatalf("Transactions.Refs(%s): refs=%v err=%v", id, refs, err)
	}
	return refs[0]
}

// TestFigures_FutureAndExcludedLinkedRefund verifies that a linked refund dated
// after today or excluded from reports does not lower its purchase on any page.
func TestFigures_FutureAndExcludedLinkedRefund(t *testing.T) {
	now := time.Date(2026, time.March, 20, 12, 0, 0, 0, time.UTC)

	checkAll := func(t *testing.T, e *figEnv, want int64) {
		t.Helper()
		rep, err := e.host.Reports.Page(e.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: figDay(2026, time.March, 1)}})
		if err != nil {
			t.Fatalf("Reports.Page: %v", err)
		}
		dash, err := e.host.Dashboard.Page(e.ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: {}}})
		if err != nil {
			t.Fatalf("Dashboard.Page: %v", err)
		}
		txp, err := e.host.Transactions.Page(e.ctx, transactions.View{Time: transactions.Time{Kind: transactions.ThisMonth}})
		if err != nil {
			t.Fatalf("Transactions.Page: %v", err)
		}
		catp, err := e.host.Categories.Page(e.ctx, categories.View{})
		if err != nil {
			t.Fatalf("Categories.Page: %v", err)
		}
		fig, err := e.host.Studio.Figure(e.ctx, "expense")
		if err != nil {
			t.Fatalf("Studio.Figure(expense): %v", err)
		}
		bp, err := e.host.Budgets.Page(e.ctx, budgets.View{})
		if err != nil {
			t.Fatalf("Budgets.Page: %v", err)
		}
		if rep.Out.Amount.Amount != want {
			t.Errorf("Reports Out = %v, want %d", rep.Out.Amount, want)
		}
		if dash.Tiles.Month.Spending.Amount.Amount != want {
			t.Errorf("Home Month Spending = %v, want %d", dash.Tiles.Month.Spending.Amount, want)
		}
		if txp.Answer.Spent.Amount.Amount != want {
			t.Errorf("Transactions Answer Spent = %v, want %d", txp.Answer.Spent.Amount, want)
		}
		if catp.Spending.Total.Amount.Amount != want {
			t.Errorf("Categories Spending Total = %v, want %d", catp.Spending.Total.Amount, want)
		}
		if fig.Value == nil || fig.Value.Money.Amount != want {
			t.Errorf("Studio expense = %+v, want %d", fig.Value, want)
		}
		if bp.Spent.Amount.Amount != want {
			t.Errorf("Budgets Spent = %v, want %d", bp.Spent.Amount, want)
		}
	}

	setup := func(t *testing.T) *figEnv {
		t.Helper()
		e := newFigEnv(t, now)
		e.addAccount("a-chk", "Checking", domain.TypeChecking, "USD", 500_00, "")
		e.addCategory("c-shop", "Shopping", categories.Spending, "")
		if _, err := e.host.Budgets.Add(e.ctx, budgets.Draft{
			ID: "b-shop", Name: "Shopping", OwnerID: budgets.Shared, CategoryIDs: []string{"c-shop"},
			Amount: *figUSD(200_00), Period: budgets.Monthly,
		}); err != nil {
			t.Fatalf("Budgets.Add: %v", err)
		}
		e.addTxn(transactions.Draft{
			ID: "t-buy", AccountID: "a-chk", Day: figDay(2026, time.March, 10),
			Payee: "Store", CategoryID: "c-shop", Amount: figUSD(100_00),
		})
		return e
	}

	t.Run("future_dated_linked_refund", func(t *testing.T) {
		e := setup(t)
		e.addTxn(transactions.Draft{
			ID: "t-ref-future", AccountID: "a-chk", Day: figDay(2026, time.March, 25),
			Payee: "Store", CategoryID: "c-shop", Amount: figUSD(100_00), ComesIn: true,
		})
		if _, err := e.host.Transactions.Link(e.ctx, transactions.Link{
			Transaction: e.refOf("t-ref-future"), Kind: transactions.LinkRefund, RecordID: "t-buy",
		}); err != nil {
			t.Fatalf("Link refund: %v", err)
		}
		checkAll(t, e, 100_00)

		// Once today reaches the refund's own day, the refund lowers the purchase everywhere.
		e.now = time.Date(2026, time.March, 25, 12, 0, 0, 0, time.UTC)
		checkAll(t, e, 0)
	})

	t.Run("excluded_linked_refund", func(t *testing.T) {
		e := setup(t)
		e.addTxn(transactions.Draft{
			ID: "t-ref-excl", AccountID: "a-chk", Day: figDay(2026, time.March, 12),
			Payee: "Store", CategoryID: "c-shop", Amount: figUSD(100_00), ComesIn: true, LeftOut: true,
		})
		if _, err := e.host.Transactions.Link(e.ctx, transactions.Link{
			Transaction: e.refOf("t-ref-excl"), Kind: transactions.LinkRefund, RecordID: "t-buy",
		}); err != nil {
			t.Fatalf("Link refund: %v", err)
		}
		checkAll(t, e, 100_00)
	})
}
