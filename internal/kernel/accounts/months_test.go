// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// "6 months" are months of the calendar, as on Net worth and Investments, and not a number of days that only
// comes close to them.
func TestTheBalanceOfTheLastMonths(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, in("USD", asset("long", "Long", domain.TypeSavings), 100_00))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "first", AccountID: "long", Date: time.Date(2024, time.May, 5, 0, 0, 0, 0, time.UTC), Amount: usd(1_00), Desc: "First"})
	api := accounts.New(f.Kernel)
	for months, first := range map[int]time.Time{
		6:  time.Date(2025, time.September, 18, 0, 0, 0, 0, time.UTC),
		12: time.Date(2025, time.March, 18, 0, 0, 0, 0, time.UTC),
		0:  time.Date(2024, time.May, 5, 0, 0, 0, 0, time.UTC),
	} {
		past := details(t, api, "long", months).Past
		if len(past) == 0 || !past[0].Day.Equal(first) || !past[len(past)-1].Day.Equal(day(18)) {
			t.Errorf("%d months: %d days, the first %v, want %v", months, len(past), past[0].Day, first)
		}
	}
}
