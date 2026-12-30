// SPDX-License-Identifier: MIT

package engineenv

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The lowest cash in 60 days leaves out a bill that was paid early, for the payment is in the balance, and
// counts one that is late. Both used to be the other way around.
func TestTheLowestCashLeavesOutWhatWasPaid(t *testing.T) {
	day := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }
	bill := func(next time.Time) Data {
		return Data{Rates: currency.Rates{Base: "USD"}, Now: day(7, 10).Add(20 * time.Hour),
			Accounts:  []domain.Account{{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100000, "USD")}},
			Recurring: []domain.Recurring{{ID: "roof", Label: "Roof", Amount: money.New(-30000, "USD"), Cadence: domain.CadenceYearly, NextDue: next}}}
	}
	paid := func(string, time.Time) (bool, error) { return true, nil }
	for _, tt := range []struct {
		name string
		data Data
		pay  func(string, time.Time) (bool, error)
		want float64
	}{
		{"open", bill(day(7, 20)), nil, 700},
		{"paid", bill(day(7, 20)), paid, 1000},
		{"late", bill(day(7, 2)), nil, 700},
	} {
		tt.data.Settled = tt.pay
		if got, known := Vars(tt.data)["bills_low_raw"]; !known || got != tt.want {
			t.Errorf("%s: the lowest cash is %v, want %v", tt.name, got, tt.want)
		}
	}
	unread := bill(day(7, 20))
	unread.Settled = func(string, time.Time) (bool, error) { return false, errors.New("unread") }
	if got, known := Vars(unread)["bills_low_raw"]; known {
		t.Errorf("the lowest cash is %v although nobody knows what was paid", got)
	}
}
