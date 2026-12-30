// SPDX-License-Identifier: MIT

package repay

import (
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestWhatIsPaidOnADebtEachMonth(t *testing.T) {
	apr := 6.0
	today := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		saved, bills, taxes int64
		term                int
		stated, want        int64
		byBills             bool
	}{
		"the saved payment":                              {saved: 480_00, bills: 50_00, stated: -25_000_00, want: 480_00},
		"bills of more than that":                        {saved: 480_00, bills: 500_00, stated: -25_000_00, want: 500_00, byBills: true},
		"a bill of a cent less":                          {saved: 500_32, bills: 500_31, stated: -25_000_00, want: 500_31, byBills: true},
		"the payment that follows from the term":         {term: 60, stated: -25_000_00, want: 483_32},
		"with a small bill beside it":                    {term: 60, bills: 50_00, stated: -25_000_00, want: 483_32},
		"with its taxes":                                 {term: 60, taxes: 100_00, bills: 483_32, stated: -25_000_00, want: 583_32},
		"a bill for that payment":                        {term: 60, bills: 483_32, stated: -25_000_00, want: 483_32, byBills: true},
		"a bill for it, a payment came late":             {term: 60, bills: 483_32, stated: -25_010_00, want: 483_32, byBills: true},
		"a bill that would take months longer":           {term: 60, bills: 470_00, stated: -25_000_00, want: 483_32},
		"a bill of more than that payment":               {term: 60, bills: 600_00, stated: -25_000_00, want: 600_00, byBills: true},
		"nobody knows the payment":                       {stated: -25_000_00},
		"nobody knows the payment, but there is a bill":  {bills: 50_00, stated: -25_000_00, want: 50_00, byBills: true},
		"nothing is owed, so nothing follows from terms": {term: 60, bills: 50_00, want: 50_00, byBills: true},
	} {
		account := domain.Account{ID: "car", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", InterestRateAPR: &apr,
			DueDayOfMonth: 15, MinPayment: money.New(c.saved, "USD")}
		if c.term > 0 {
			account.TermMonths, account.OriginationDate = c.term, time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
		}
		if c.taxes > 0 {
			part := money.New(c.taxes, "USD")
			account.PaymentIncludes = &part
		}
		got, byBills, err := EachMonth(account, c.stated, today, money.New(c.bills, "USD"), bills.Covers(c.bills, c.saved, 0))
		if err != nil || got != money.New(c.want, "USD") || byBills != c.byBills {
			t.Errorf("%s: %v, by bills %t, %v; want %d, %t", name, got, byBills, err, c.want, c.byBills)
		}
	}
	account := domain.Account{ID: "car", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", InterestRateAPR: &apr, TermMonths: 60, OriginationDate: today}
	if _, _, err := EachMonth(account, math.MinInt64, today, money.Zero("USD"), false); err == nil {
		t.Error("a balance that is no amount got a payment")
	}
}
