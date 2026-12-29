// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The lowest point ahead is one below what the account holds today. A bill that is late still has to be paid, and it is
// no part of that balance.
func TestTheLowestPointIsBelowTheBalanceOfToday(t *testing.T) {
	bill := func(id string, amount int64, due int) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: "checking", Amount: usd(-amount), Cadence: domain.CadenceYearly, NextDue: day(due)}
	}
	pay := domain.Recurring{ID: "Pay", Label: "Pay", AccountID: "checking", Amount: usd(500_00), Cadence: domain.CadenceYearly, NextDue: day(18)}
	for name, c := range map[string]struct {
		items []domain.Recurring
		want  *accounts.LowPoint
	}{
		"only a late bill": {[]domain.Recurring{bill("Rent", 60_00, 11)},
			&accounts.LowPoint{DayBalance: accounts.DayBalance{Day: day(18), Amount: usd(26_00)}, Cause: "Rent"}},
		"a late bill and a later one": {[]domain.Recurring{bill("Rent", 60_00, 11), bill("Gym", 5_00, 20)},
			&accounts.LowPoint{DayBalance: accounts.DayBalance{Day: day(20), Amount: usd(21_00)}, Cause: "Gym"}},
		"only money that comes":                             {[]domain.Recurring{{ID: "Pay", Label: "Pay", AccountID: "checking", Amount: usd(500_00), Cadence: domain.CadenceYearly, NextDue: day(20)}}, nil},
		"money that comes today and a bill that takes less": {[]domain.Recurring{pay, bill("Gym", 300_00, 20)}, nil},
	} {
		f, api := sweeping(t)
		kerneltest.Seed(t, f, kernel.Recurring, c.items...)
		got := details(t, api, "checking", 6)
		if got.Row.Amount == nil || *got.Row.Amount != usd(86_00) {
			t.Fatalf("Checking holds %v", got.Row.Amount)
		}
		if (got.Low == nil) != (c.want == nil) || got.Low != nil && *got.Low != *c.want {
			t.Errorf("%s: the lowest point is %+v, want %+v", name, got.Low, c.want)
		}
	}
}
