// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringview"
)

func TestIssue534ForecastUsesKernelForOverdueMinimumsPaidPaychecksAndFuture(t *testing.T) {
	app := primaryAccountsGoalsApp(t)
	settings, err := app.Store().GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.BaseCurrency = "USD"
	settings.FXRates = nil
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	// Start with $5,000.00 checking today, plus a $1,000.00 transaction dated next week.
	if err := app.PutAccount(domain.Account{
		ID: "chk", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking,
		Currency: "USD", OpeningBalance: money.New(5000_00, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{
		ID: "future-tx", AccountID: "chk", Date: today.AddDate(0, 0, 7),
		Amount: money.New(1000_00, "USD"), Payee: "Bonus", Desc: "Bonus",
	}); err != nil {
		t.Fatal(err)
	}
	// Credit card minimum payment of $35.00 due in 5 days.
	if err := app.PutAccount(domain.Account{
		ID: "card", Name: "Card", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		Currency: "USD", OpeningBalance: money.New(-500_00, "USD"),
		MinPayment: money.New(35_00, "USD"), DueDayOfMonth: today.AddDate(0, 0, 5).Day(),
	}); err != nil {
		t.Fatal(err)
	}
	// Overdue bill of $30.00 due 7 days ago.
	if err := app.PutRecurring(domain.Recurring{
		ID: "overdue-bill", Label: "Water", Amount: money.New(-30_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, -7), AccountID: "chk",
	}); err != nil {
		t.Fatal(err)
	}
	// Rent of $1,500.00 due in 3 days, already marked paid.
	rentDue := today.AddDate(0, 0, 3)
	if err := app.PutRecurring(domain.Recurring{
		ID: "rent", Label: "Rent", Amount: money.New(-1500_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: rentDue, AccountID: "chk",
	}); err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(app, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Recurring.MarkPaid(context.Background(), "recurring:rent", rentDue); err != nil {
		t.Fatal(err)
	}
	// Two paychecks of $2,400.00 and $600.00 due in 10 and 12 days.
	if err := app.PutRecurring(domain.Recurring{
		ID: "pay-big", Label: "Big pay", Amount: money.New(2400_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 10), AccountID: "chk",
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.PutRecurring(domain.Recurring{
		ID: "pay-small", Label: "Small pay", Amount: money.New(600_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 12), AccountID: "chk",
	}); err != nil {
		t.Fatal(err)
	}
	// Bill in EUR without a rate so Missing names EUR.
	if err := app.PutRecurring(domain.Recurring{
		ID: "eur-bill", Label: "Euro", Amount: money.New(-10_00, "EUR"),
		Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 4), AccountID: "chk",
	}); err != nil {
		t.Fatal(err)
	}

	rv := computeRhythm(app, now, false)
	if rv.ForecastErr != nil {
		t.Fatalf("computeRhythm forecast error: %v", rv.ForecastErr)
	}
	// Today's cash excludes the future-dated +$1,000.00 transaction.
	if rv.PayCycle.StartMinor != 5000_00 {
		t.Fatalf("StartMinor = %d, want 500000 (future tx excluded)", rv.PayCycle.StartMinor)
	}
	// Day 0 balance includes the overdue -$30.00 bill.
	if len(rv.PayCycle.Cushion) == 0 || rv.PayCycle.Cushion[0].Balance != 4970_00 {
		t.Fatalf("day 0 balance = %+v, want 497000 (overdue $30 counted today)", rv.PayCycle.Cushion[:min(1, len(rv.PayCycle.Cushion))])
	}
	// Missing currency EUR is named.
	if !slices.Equal(rv.ForecastMissing, []string{"EUR"}) {
		t.Fatalf("ForecastMissing = %v, want [EUR]", rv.ForecastMissing)
	}
	// Rent paid early is NOT counted again on day 3.
	for _, ev := range rv.Tide {
		if ev.Label == "Rent" {
			t.Fatalf("paid rent was counted again in forecast events: %+v", ev)
		}
	}
	// Credit card minimum payment IS counted in forecast events.
	foundMin := false
	var smallPay int64
	for _, ev := range rv.Tide {
		if ev.Label == "Card" && ev.Amount == -35_00 {
			foundMin = true
		}
		if ev.Label == "Small pay" {
			smallPay = ev.Amount
		}
	}
	if !foundMin {
		t.Fatalf("credit card minimum (-3500) missing from forecast events: %+v", rv.Tide)
	}
	// Small paycheck adds $600.00, not $2,400.00.
	if smallPay != 600_00 {
		t.Fatalf("small paycheck event = %d, want 60000", smallPay)
	}

	// Verify calendar closing balance for today includes the overdue -$30.00 bill.
	closing, _ := rhyProjectedClosing(app, recurringview.AgendaSpan{}, today, "USD", now)
	if got := closing[today.Format("2006-01-02")]; got != 4970_00 {
		t.Fatalf("calendar today closing = %d, want 497000", got)
	}
	// Remove the unrated EUR bill so later calendar days have complete balances too.
	if _, err := host.Recurring.Remove(context.Background(), "eur-bill"); err != nil {
		t.Fatal(err)
	}
	day12 := today.AddDate(0, 0, 12)
	closing, _ = rhyProjectedClosing(app, recurringview.AgendaSpan{}, day12, "USD", now)
	wantDay12 := int64(4970_00 - 35_00 + 1000_00 + 2400_00 + 600_00)
	if got := closing[day12.Format("2006-01-02")]; got != wantDay12 {
		t.Fatalf("calendar day 12 closing = %d, want %d", got, wantDay12)
	}
}
