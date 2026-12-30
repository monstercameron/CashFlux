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
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

func TestStudioStepsCategoriesAddUpMatchesHomeAndExpense(t *testing.T) {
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

	start := money.New(5000_00, "USD")
	if _, err := h.Accounts.Add(ctx, accounts.Draft{
		ID:      "a-chk",
		Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start:   &accounts.Start{Amount: start},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Categories.Add(ctx, categories.Draft{ID: "c-groc", Name: "Groceries", Kind: categories.Spending}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Categories.Add(ctx, categories.Draft{ID: "c-shop", Name: "Shopping", Kind: categories.Spending}); err != nil {
		t.Fatal(err)
	}

	amt := func(n int64) *money.Money { m := money.New(n, "USD"); return &m }
	for _, d := range []transactions.Draft{
		{ID: "t-groc", AccountID: "a-chk", Day: time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC), Payee: "Market", Amount: amt(200_00), CategoryID: "c-groc"},
		{ID: "t-shop", AccountID: "a-chk", Day: time.Date(2026, 10, 4, 0, 0, 0, 0, time.UTC), Payee: "Store", Amount: amt(60_00), CategoryID: "c-shop"},
		{ID: "t-back", AccountID: "a-chk", Day: time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC), Payee: "Store Return", Amount: amt(100_00), CategoryID: "c-shop", ComesIn: true, MoneyBack: true},
	} {
		if _, err := h.Transactions.Add(ctx, d); err != nil {
			t.Fatal(err)
		}
	}

	want := money.New(160_00, "USD")
	home, err := h.Dashboard.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileMonth: {}}})
	if err != nil {
		t.Fatal(err)
	}
	if home.Tiles.Month.Spending.Amount != want {
		t.Fatalf("Home spending = %v, want %v", home.Tiles.Month.Spending.Amount, want)
	}
	sc, err := h.Studio.Check(ctx, "expense")
	if err != nil || sc.Value == nil || sc.Value.Money != want {
		t.Fatalf("Studio.Check(expense) = %+v, %v, want %v", sc.Value, err, want)
	}
	shown, err := h.Studio.Preview(ctx, studio.Draft{
		ID: "tile-cat-sum", Title: "Category Spending Total", Kind: studio.Steps, Time: studio.ThisMonth,
		Steps: []studio.Step{
			{ID: "s1", Kind: studio.Take, Of: studio.Categories},
			{ID: "s2", Kind: studio.AddUp, From: []string{"s1"}, Column: "amount", Sum: studio.Added},
			{ID: "s3", Kind: studio.Show, From: []string{"s2"}, As: studio.Figure},
		},
	}, studio.View{})
	if err != nil || len(shown.Lines) == 0 || shown.Lines[0].Value.Money != want {
		t.Fatalf("Studio Steps Take(Categories)->AddUp(amount) = %+v, %v, want %v", shown.Lines, err, want)
	}
}
