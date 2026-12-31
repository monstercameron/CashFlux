// SPDX-License-Identifier: MIT

package bills

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

func TestUpcomingAllClassifiesRecurringLiabilityPaymentAsTransfer(t *testing.T) {
	accounts := []domain.Account{
		{ID: "checking", Name: "Joint Checking", Class: domain.ClassAsset, Currency: "USD"},
		{ID: "mortgage", Name: "Mortgage", Class: domain.ClassLiability, Currency: "USD", MinPayment: money.New(148000, "USD")},
	}
	recurring := []domain.Recurring{{
		ID: "mortgage-payment", Label: "Mortgage payment", Amount: money.New(-148000, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: d(2026, time.November, 1), AccountID: "checking",
	}}
	got := UpcomingAll(accounts, recurring, d(2026, time.October, 20), currency.Rates{})
	if len(got) != 1 {
		t.Fatalf("upcoming bills = %d, want one", len(got))
	}
	if got[0].TransferAccountID != "mortgage" || got[0].TransferAccountName != "Mortgage" {
		t.Fatalf("scheduled transfer = %#v", got[0])
	}
}

func TestNextDue(t *testing.T) {
	cases := []struct {
		name   string
		dueDay int
		from   time.Time
		want   time.Time
	}{
		{"later this month", 15, d(2026, time.June, 10), d(2026, time.June, 15)},
		{"due today", 15, d(2026, time.June, 15), d(2026, time.June, 15)},
		{"already passed -> next month", 15, d(2026, time.June, 20), d(2026, time.July, 15)},
		{"month-end clamp Feb non-leap", 31, d(2026, time.February, 5), d(2026, time.February, 28)},
		{"month-end clamp Feb leap", 31, d(2024, time.February, 5), d(2024, time.February, 29)},
		{"31st in a 31-day month", 31, d(2026, time.January, 5), d(2026, time.January, 31)},
		{"year rollover", 10, d(2026, time.December, 20), d(2027, time.January, 10)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NextDue(tc.dueDay, tc.from); !got.Equal(tc.want) {
				t.Errorf("NextDue(%d, %s) = %s, want %s", tc.dueDay,
					tc.from.Format("2006-01-02"), got.Format("2006-01-02"), tc.want.Format("2006-01-02"))
			}
		})
	}
}

func liability(id, name string, dueDay int, minPay int64) domain.Account {
	return domain.Account{
		ID: id, Name: name, Class: domain.ClassLiability,
		DueDayOfMonth: dueDay, MinPayment: money.New(minPay, "USD"),
	}
}

func TestUpcoming(t *testing.T) {
	now := d(2026, time.June, 10)
	accounts := []domain.Account{
		liability("card", "Visa", 15, 5000),     // due Jun 15
		liability("loan", "Car loan", 1, 30000), // due Jul 1 (the 1st already passed this month)
		{ID: "checking", Name: "Checking", Class: domain.ClassAsset},
		liability("nodue", "No due day", 0, 5000),   // no due day → skipped
		liability("nopay", "No min payment", 20, 0), // no min payment → skipped
		func() domain.Account { a := liability("arch", "Archived", 5, 1000); a.Archived = true; return a }(),
	}
	got := Upcoming(accounts, now)
	if len(got) != 2 {
		t.Fatalf("got %d bills, want 2 (Visa, Car loan): %+v", len(got), got)
	}
	// Soonest first: Visa Jun 15 before Car loan Jul 1.
	if got[0].AccountID != "card" || !got[0].DueDate.Equal(d(2026, time.June, 15)) || got[0].DaysUntil != 5 {
		t.Errorf("bill 0 = %+v, want Visa due Jun 15 in 5 days", got[0])
	}
	if got[1].AccountID != "loan" || !got[1].DueDate.Equal(d(2026, time.July, 1)) {
		t.Errorf("bill 1 = %+v, want Car loan due Jul 1", got[1])
	}
	if got[0].Amount.Amount != 5000 {
		t.Errorf("Visa amount = %d, want 5000", got[0].Amount.Amount)
	}
}

func TestUpcomingSkipsUtilities(t *testing.T) {
	now := d(2026, time.June, 10)
	power := domain.Account{
		ID: "power", Name: "City Power", Class: domain.ClassLiability, Type: domain.TypeUtilities,
		Currency: "USD", DueDayOfMonth: 15, MinPayment: money.New(12000, "USD"),
	}
	card := domain.Account{
		ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		Currency: "USD", DueDayOfMonth: 20, MinPayment: money.New(5000, "USD"),
	}
	got := Upcoming([]domain.Account{power, card}, now)
	if len(got) != 1 || got[0].AccountID != "card" {
		t.Fatalf("Upcoming = %+v, want only Visa", got)
	}
	all := UpcomingAll([]domain.Account{power, card}, nil, now, currency.Rates{})
	if len(all) != 1 || all[0].AccountID != "card" {
		t.Fatalf("UpcomingAll = %+v, want only Visa", all)
	}
}

func TestUpcomingAllIncludesRecurringOutflows(t *testing.T) {
	now := d(2026, time.June, 10)
	accounts := []domain.Account{
		liability("card", "Visa", 15, 5000),
	}
	recurring := []domain.Recurring{
		{
			ID:      "rent",
			Label:   "Rent",
			Amount:  money.New(-150000, "USD"),
			Cadence: domain.CadenceMonthly,
			NextDue: d(2026, time.June, 1),
		},
		{
			ID:      "paycheck",
			Label:   "Paycheck",
			Amount:  money.New(250000, "USD"),
			Cadence: domain.CadenceMonthly,
			NextDue: d(2026, time.June, 14),
		},
		{
			ID:      "gym",
			Label:   "Gym",
			Amount:  money.New(-3000, "USD"),
			Cadence: domain.CadenceWeekly,
			NextDue: d(2026, time.June, 8),
		},
	}

	got := UpcomingAll(accounts, recurring, now, currency.Rates{})
	if len(got) != 3 {
		t.Fatalf("got %d bills, want account + 2 recurring outflows: %+v", len(got), got)
	}
	if got[0].Name != "Visa" || !got[0].DueDate.Equal(d(2026, time.June, 15)) {
		t.Fatalf("first = %+v, want Visa on Jun 15 by id tie-break", got[0])
	}
	if got[1].Name != "Gym" || !got[1].DueDate.Equal(d(2026, time.June, 15)) {
		t.Fatalf("second = %+v, want weekly gym advanced to Jun 15", got[1])
	}
	if got[2].Name != "Rent" || !got[2].DueDate.Equal(d(2026, time.July, 1)) || got[2].Amount.Amount != 150000 {
		t.Fatalf("third = %+v, want rent advanced to Jul 1 with positive amount", got[2])
	}
	for _, b := range got {
		if b.Name == "Paycheck" {
			t.Fatal("income recurring item should not become a bill")
		}
	}
}

func TestUpcomingAllSkipsInvalidRecurring(t *testing.T) {
	now := d(2026, time.June, 10)
	got := UpcomingAll(nil, []domain.Recurring{
		{ID: "", Label: "No ID", Amount: money.New(-100, "USD"), Cadence: domain.CadenceMonthly, NextDue: now},
		{ID: "nolabel", Amount: money.New(-100, "USD"), Cadence: domain.CadenceMonthly, NextDue: now},
		{ID: "nodue", Label: "No due", Amount: money.New(-100, "USD"), Cadence: domain.CadenceMonthly},
	}, now, currency.Rates{})
	if len(got) != 0 {
		t.Fatalf("invalid recurring produced bills: %+v", got)
	}
}

func TestUpcomingAllSkipsPausedRecurring(t *testing.T) {
	now := d(2026, time.June, 10)
	recurring := []domain.Recurring{{
		ID: "netflix", Label: "Netflix", Amount: money.New(-1599, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: now, Paused: true,
	}}

	if got := UpcomingAll(nil, recurring, now, currency.Rates{}); len(got) != 0 {
		t.Fatalf("upcoming bills = %+v, want no bills for paused recurring", got)
	}
}

func TestUpcomingAllRecurringBillDueTodayInNewYork(t *testing.T) {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load New York location: %v", err)
	}
	now := time.Date(2026, time.October, 20, 10, 0, 0, 0, newYork)
	due := d(2026, time.October, 20)
	recurring := []domain.Recurring{{
		ID: "rent", Label: "Rent", Amount: money.New(-150000, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: due,
	}}

	got := UpcomingAll(nil, recurring, now, currency.Rates{})
	if len(got) != 1 {
		t.Fatalf("upcoming bills = %d, want today's recurring bill", len(got))
	}
	if !got[0].DueDate.Equal(due) || got[0].DaysUntil != 0 {
		t.Errorf("today's bill = due %s, days until %d; want %s and 0", got[0].DueDate, got[0].DaysUntil, due)
	}
}
