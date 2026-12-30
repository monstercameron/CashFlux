// SPDX-License-Identifier: MIT

package bills

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBookingIDAndBookedKeyMatchSprintf(t *testing.T) {
	ids := []string{"", "rent", "with spaces", `quote"and\slash`, "café-日本語", "long-recurring-identifier-0123456789-abcdefghijklmnopqrstuvwxyz-extra-length"}
	dates := []time.Time{
		time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC),
		time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC),
	}
	for _, id := range ids {
		for _, d := range dates {
			wantID := fmt.Sprintf("recurring:%q:%s", id, dateutil.FormatDate(d))
			if got := BookingID(id, d); got != wantID {
				t.Fatalf("BookingID(%q, %s) = %q, want %q", id, d, got, wantID)
			}
			wantKey := "recurring-occurrence:" + wantID
			if got := BookedKey(id, d); got != wantKey {
				t.Fatalf("BookedKey(%q, %s) = %q, want %q", id, d, got, wantKey)
			}
		}
	}
}

func TestOutstandingShortCircuitsMergedIdentities(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }
	accounts := []domain.Account{
		{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 25, MinPayment: money.New(9900, "USD")},
		{ID: "card", Name: "Card", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 26, MinPayment: money.New(4500, "USD")},
	}
	recurring := []domain.Recurring{
		{ID: "loan-r", Label: "Loan payment", Amount: money.New(-9900, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(25)},
		{ID: "card-r", Label: "Card payment", Amount: money.New(-4500, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(26)},
	}
	done := map[string]bool{
		"recurring:loan-r": true, // settled under recurring id -> should not check "loan"
		"card":             true, // settled only under anchor account id -> must check both
	}
	var calls []string
	settled := func(id string, _ time.Time) (bool, error) {
		calls = append(calls, id)
		return done[id], nil
	}
	got, err := Outstanding(accounts, recurring, settled, day(18), day(28), currency.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected all merged bills settled, got %+v", got)
	}
	wantCalls := []string{"recurring:loan-r", "recurring:card-r", "card"}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Fatalf("settled calls = %v, want %v", calls, wantCalls)
	}
}

func BenchmarkBillsOutstanding(b *testing.B) {
	today := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	until := today.AddDate(0, 0, 30)
	accounts := []domain.Account{
		{ID: "card", Name: "Card", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 15, MinPayment: money.New(4500, "USD")},
		{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Currency: "USD", DueDayOfMonth: 22, MinPayment: money.New(32000, "USD")},
	}
	recurring := []domain.Recurring{
		{ID: "rent", Label: "Rent", Amount: money.New(-100000, "USD"), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(-2, 0, -5)},
		{ID: "gym", Label: "Gym", Amount: money.New(-4000, "USD"), Cadence: domain.CadenceWeekly, NextDue: today.AddDate(-1, 0, -2)},
		{ID: "card-r", Label: "Card pay", Amount: money.New(-4500, "USD"), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 2)},
		{ID: "loan-r", Label: "Loan pay", Amount: money.New(-32000, "USD"), Cadence: domain.CadenceMonthly, NextDue: today.AddDate(0, 0, 4)},
	}
	settled := func(id string, due time.Time) (bool, error) {
		_ = BookedKey(id, due)
		return false, nil
	}
	b.Run("Outstanding", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := Outstanding(accounts, recurring, settled, today, until, currency.Rates{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("old/BookedKey", func(b *testing.B) {
		b.ReportAllocs()
		var s string
		for b.Loop() {
			s = "recurring-occurrence:" + fmt.Sprintf("recurring:%q:%s", "rent", dateutil.FormatDate(today))
		}
		_ = s
	})
	b.Run("new/BookedKey", func(b *testing.B) {
		b.ReportAllocs()
		var s string
		for b.Loop() {
			s = BookedKey("rent", today)
		}
		_ = s
	})
}
