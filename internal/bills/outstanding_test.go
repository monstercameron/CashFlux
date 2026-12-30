// SPDX-License-Identifier: MIT

package bills

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestOutstanding(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	item := func(id string, cadence domain.RecurringCadence, due int, change func(*domain.Recurring)) domain.Recurring {
		r := domain.Recurring{ID: id, Label: id, Amount: money.New(-1000, "USD"), Cadence: cadence, NextDue: day(due)}
		if change != nil {
			change(&r)
		}
		return r
	}
	accounts := []domain.Account{
		{ID: "card", Name: "Card", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 20, MinPayment: money.New(2500, "USD")},
		{ID: "missed", Name: "Missed", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 10, MinPayment: money.New(2600, "USD")},
		{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 25, MinPayment: money.New(9900, "USD")},
	}
	recurring := []domain.Recurring{
		item("weekly", domain.CadenceWeekly, 2, nil), // the 2nd is dealt with, the 9th and 16th are not
		item("coming", domain.CadenceWeekly, 21, nil),
		item("collected", domain.CadenceMonthly, 12, func(r *domain.Recurring) { r.Autopay = true }),
		item("paused", domain.CadenceMonthly, 12, func(r *domain.Recurring) { r.Paused = true }),
		item("pay", domain.CadenceMonthly, 12, func(r *domain.Recurring) { r.Amount = money.New(5000, "USD") }),
		item("undated", domain.CadenceMonthly, 12, func(r *domain.Recurring) { r.NextDue = time.Time{} }),
		item("once", "", 5, nil),
		item("later", domain.CadenceMonthly, 30, nil),
		item("loan payment", domain.CadenceMonthly, 25, func(r *domain.Recurring) { r.Amount = money.New(-9900, "USD") }),
	}
	done := map[string]bool{"recurring:weekly|2": true, "loan|25": true, "card|20": true, "recurring:once|5": true}
	settled := func(id string, due time.Time) (bool, error) {
		return done[id+"|"+due.Format("2")], nil
	}
	got, err := Outstanding(accounts, recurring, settled, day(18), day(28), currency.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		id        string
		due, days int
	}{{"recurring:weekly", 9, -9}, {"recurring:coming", 21, 3}, {"recurring:weekly", 23, 5}, {"recurring:coming", 28, 10}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, w := range want {
		if got[i].AccountID != w.id || !got[i].DueDate.Equal(day(w.due)) || got[i].DaysUntil != w.days {
			t.Errorf("%d: got %s on %s, want %s on the %d", i, got[i].AccountID, got[i].DueDate, w.id, w.due)
		}
	}
	if got[0].Missed != 1 || got[1].Missed != 0 {
		t.Errorf("%d and %d more were missed, want 1 and 0", got[0].Missed, got[1].Missed)
	}
	broken := errors.New("unreadable")
	for _, from := range []int{18, 1} {
		if _, err := Outstanding(accounts, recurring, func(string, time.Time) (bool, error) { return false, broken }, day(from), day(28), currency.Rates{}); !errors.Is(err, broken) {
			t.Errorf("from the %d: %v", from, err)
		}
	}
}

// What is open of debts goes between the other bills, by day.
func TestWithBehind(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	list := []Bill{{AccountID: "a", DueDate: day(3)}, {AccountID: "b", DueDate: day(20)}}
	accounts := []domain.Account{{ID: "card"}}
	behind := func(asked []domain.Account) ([]Bill, error) {
		return []Bill{{AccountID: asked[0].ID, DueDate: day(10), Waiting: true}}, nil
	}
	got, err := WithBehind(list, accounts, behind)
	if err != nil || len(got) != 3 || got[0].AccountID != "a" || got[1].AccountID != "card" || !got[1].Waiting || got[2].AccountID != "b" {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := WithBehind(list, accounts, nil); err != nil || len(got) != 2 {
		t.Errorf("%+v, %v", got, err)
	}
	broken := errors.New("unreadable")
	if _, err := WithBehind(list, accounts, func([]domain.Account) ([]Bill, error) { return nil, broken }); !errors.Is(err, broken) {
		t.Error(err)
	}
}

func TestOutstandingOverdueDebtKeepsIdentity(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	accounts := []domain.Account{
		{ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 10, MinPayment: money.New(500_00, "USD")},
		{ID: "loan2", Name: "Student Loan", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 10, MinPayment: money.New(500_00, "USD")},
		{ID: "card", Name: "Store Card", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 8, MinPayment: money.New(120_00, "USD")},
	}
	recurring := []domain.Recurring{
		{ID: "bill-loan", Label: "Auto Loan", Amount: money.New(-500_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(10), PaysAccountID: "loan"},
		{ID: "bill-extra", Label: "Extra Student", Amount: money.New(-50_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(9), PaysAccountID: "loan2"},
		{ID: "bill-card", Label: "Monthly bill", Amount: money.New(-120_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(8)},
	}
	never := func(string, time.Time) (bool, error) { return false, nil }
	got, err := Outstanding(accounts, recurring, never, day(12), day(31), currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Bill{}
	for _, b := range got {
		if b.DaysUntil < 0 {
			byID[b.AccountID] = b
		}
	}
	if b := byID["recurring:bill-loan"]; b.TransferAccountID != "loan" || b.AnchorAccountID != "loan" {
		t.Errorf("overdue linked stand-in lost debt identity: %+v", b)
	}
	if b := byID["recurring:bill-extra"]; b.TransferAccountID != "loan2" || b.AnchorAccountID != "" {
		t.Errorf("overdue extra bill identity mismatch: %+v", b)
	}
	if b := byID["recurring:bill-card"]; b.AnchorAccountID != "card" {
		t.Errorf("overdue unlinked matching bill lost anchor: %+v", b)
	}
	// Marking the debt statement settled settles the overdue stand-in too.
	markedLoan := func(id string, due time.Time) (bool, error) {
		return id == "loan" && due.Equal(day(10)), nil
	}
	got2, err := Outstanding(accounts, recurring[:1], markedLoan, day(12), day(31), currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range got2 {
		if b.AccountID == "recurring:bill-loan" && b.DaysUntil < 0 {
			t.Errorf("overdue stand-in stayed open after debt anchor was marked settled: %+v", b)
		}
	}
}
