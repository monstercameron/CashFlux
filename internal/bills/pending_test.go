// SPDX-License-Identifier: MIT

package bills

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPendingInWindow(t *testing.T) {
	now := time.Date(2026, 7, 17, 10, 0, 0, 0, time.UTC)
	end := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	bill := func(name string, minor int64, due time.Time) Bill {
		acct := ""
		if name == "Car Loan" {
			acct = "acct-car"
		}
		return Bill{AccountID: acct, Name: name, Amount: money.New(minor, "USD"), DueDate: due}
	}
	carDue := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	hoaDue := time.Date(2026, 7, 28, 0, 0, 0, 0, time.UTC)
	augDue := time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC)
	pastDue := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)

	all := []Bill{
		bill("Car Loan", 48000, carDue),
		bill("HOA dues", 38000, hoaDue),
		bill("Mortgage", 148000, augDue),  // next month — outside the window
		bill("Water bill", 6000, pastDue), // already behind now — not "upcoming"
	}

	tests := []struct {
		name    string
		txns    []billmatch.Txn
		settled map[string]bool
		want    []string
	}{
		{"nothing posted → both this-month bills pending", nil, nil, []string{"Car Loan", "HOA dues"}},
		{"car paid early → suppressed", []billmatch.Txn{
			{ID: "t1", Date: time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC), Payee: "Car Loan", AmountMinor: -48000, Currency: "USD"},
		}, nil, []string{"HOA dues"}},
		{"unrelated posting → still pending", []billmatch.Txn{
			{ID: "t2", Date: carDue, Payee: "Groceries", AmountMinor: -4800, Currency: "USD"},
		}, nil, []string{"Car Loan", "HOA dues"}},
		{"explicitly linked payment settles by account id", nil,
			map[string]bool{"acct-car": true}, []string{"HOA dues"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := PendingInWindow(all, tc.txns, tc.settled, now, end)
			names := make([]string, 0, len(got))
			for _, b := range got {
				names = append(names, b.Name)
			}
			if len(names) != len(tc.want) {
				t.Fatalf("PendingInWindow = %v, want %v", names, tc.want)
			}
			for i := range names {
				if names[i] != tc.want[i] {
					t.Fatalf("PendingInWindow = %v, want %v", names, tc.want)
				}
			}
		})
	}
}

func TestPendingInWindowKeepsBillDueTodayInNewYork(t *testing.T) {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load New York location: %v", err)
	}
	now := time.Date(2026, time.October, 20, 10, 0, 0, 0, newYork)
	due := time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, time.October, 21, 0, 0, 0, 0, time.UTC)
	all := []Bill{{
		AccountID: "recurring:rent",
		Name:      "Rent",
		Amount:    money.New(150000, "USD"),
		DueDate:   due,
	}}

	got := PendingInWindow(all, nil, nil, now, end)
	if len(got) != 1 || got[0].Name != "Rent" {
		t.Fatalf("pending bills = %+v, want today's Rent bill", got)
	}
}

// #555: bills in another currency are converted into the total when a rate exists and named in
// Missing when none does, even when the foreign-currency bill falls due first.
func TestPendingMonthMultiCurrencyAndMissingRate(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	accounts := []domain.Account{{
		ID: "eur-loan", Name: "Euro loan", Currency: "EUR", Class: domain.ClassLiability, Type: domain.TypeLoan,
		MinPayment: money.New(300_00, "EUR"), DueDayOfMonth: 20,
	}}
	recurring := []domain.Recurring{{
		ID: "rent", Label: "Rent", Amount: money.New(-1200_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 3, 25, 0, 0, 0, 0, time.UTC),
	}}

	withRate := PendingMonth(accounts, recurring, nil, nil, now, currency.Rates{
		Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25}),
	})
	if len(withRate.Bills) != 2 || withRate.Total != money.New(1575_00, "USD") || len(withRate.Missing) != 0 {
		t.Fatalf("with rate = %+v, want 2 bills totaling $1,575.00 with no missing", withRate)
	}

	noRate := PendingMonth(accounts, recurring, nil, nil, now, currency.Rates{Base: "USD"})
	if len(noRate.Bills) != 2 || noRate.Total != money.New(1200_00, "USD") || !slices.Equal(noRate.Missing, []string{"EUR"}) {
		t.Fatalf("without rate = %+v, want 2 bills totaling $1,200.00 missing [EUR]", noRate)
	}
}

// #555: a $5 transfer to a card with a $400 minimum payment must leave $395 still due rather than
// dropping the card bill for the rest of the month.
func TestPendingMonthPartialCardPaymentLeavesRemainder(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	accounts := []domain.Account{{
		ID: "card", Name: "Visa", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		MinPayment: money.New(400_00, "USD"), DueDayOfMonth: 20,
	}}
	txns := []domain.Transaction{{
		ID: "t1", Date: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC),
		AccountID: "card", TransferAccountID: "chk", Amount: money.New(5_00, "USD"),
	}}
	got := PendingMonth(accounts, nil, txns, nil, now, currency.Rates{Base: "USD"})
	if len(got.Bills) != 1 || got.Bills[0].Amount != money.New(395_00, "USD") || got.Total != money.New(395_00, "USD") {
		t.Fatalf("after $5 transfer = %+v, want 1 bill for $395.00", got)
	}

	// Paying the remaining $395 settles the card bill.
	txns = append(txns, domain.Transaction{
		ID: "t2", Date: time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC),
		AccountID: "card", TransferAccountID: "chk", Amount: money.New(395_00, "USD"),
	})
	settled := PendingMonth(accounts, nil, txns, nil, now, currency.Rates{Base: "USD"})
	if len(settled.Bills) != 0 || settled.Total != money.New(0, "USD") {
		t.Fatalf("after full $400 = %+v, want 0 pending bills", settled)
	}
}
