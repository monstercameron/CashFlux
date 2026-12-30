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
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The page and the line that is opened from it show the same francs for which there is no exchange rate.
func TestReportsLineShowsPaymentsWithoutAnExchangeRate(t *testing.T) {
	ctx := context.Background()
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return day(15) })
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
	h, err := apphost.New(app, apphost.Options{Device: new(household.Memory)})
	if err != nil {
		t.Fatal(err)
	}
	for id, currency := range map[string]string{"a-usd": "USD", "a-chf": "CHF"} {
		if _, err := h.Accounts.Add(ctx, accounts.Draft{
			ID:      id,
			Details: accountedit.Details{Name: id, Type: domain.TypeChecking, Currency: currency, OwnerID: domain.GroupOwnerID},
			Start:   &accounts.Start{Amount: money.New(5000_00, currency)},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Categories.Add(ctx, categories.Draft{ID: "c-groc", Name: "Groceries", Kind: categories.Spending}); err != nil {
		t.Fatal(err)
	}
	dollars, francs := money.New(100_00, "USD"), money.New(500_00, "CHF")
	for _, d := range []transactions.Draft{
		{ID: "t-usd", AccountID: "a-usd", Day: day(5), Payee: "Trader Joes", Amount: &dollars, CategoryID: "c-groc"},
		{ID: "t-chf", AccountID: "a-chf", Day: day(6), Payee: "Migros", Amount: &francs, CategoryID: "c-groc"},
	} {
		if _, err := h.Transactions.Add(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	view := reports.View{Time: reports.Time{Kind: reports.Month, From: day(1)}}
	page, err := h.Reports.Page(ctx, view)
	if err != nil {
		t.Fatal(err)
	}
	unrated := func(l reports.Line) bool { return l.Kind == reports.NoRate && l.Amount == francs }
	if !slices.ContainsFunc(page.Went.Lines, unrated) {
		t.Fatalf("the page does not show the francs: %+v", page.Went.Lines)
	}
	d, err := h.Reports.Line(ctx, view, "c-groc", 50)
	if err != nil {
		t.Fatal(err)
	}
	if d.Line.Amount != dollars || d.Count != 2 || len(d.Payments) != 2 || !slices.Equal(d.Missing, page.Out.Missing) || !slices.ContainsFunc(d.Parts, unrated) {
		t.Errorf("groceries: %+v", d)
	}
	if first := d.Payments[0]; first.TransactionID != "t-chf" || !first.NoRate || first.Counted != francs {
		t.Errorf("the francs: %+v", first)
	}
}
