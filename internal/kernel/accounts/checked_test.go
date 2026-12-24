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

// A balance can be confirmed on a day without a time, which is stored as midnight UTC, or at a moment.
func TestCheckedDayIsTheHouseholdsOwn(t *testing.T) {
	zone := func(hours int) *time.Location { return time.FixedZone("", hours*60*60) }
	moment := func(hour int) time.Time { return time.Date(2026, time.March, 16, hour, 30, 0, 0, time.UTC) }
	for _, test := range []struct {
		name     string
		zone     *time.Location
		at, want time.Time
	}{
		{"a day, west", zone(-5), day(16), day(16)},
		{"a day, east", zone(9), day(16), day(16)},
		{"a moment, west", zone(-5), moment(3), day(15)},
		{"a moment, east", zone(9), moment(20), day(17)},
		{"never", zone(-5), time.Time{}, time.Time{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(kerneltest.Now.In(test.zone))
			account := asset("a", "A", domain.TypeChecking)
			account.BalanceAsOf = test.at
			kerneltest.Seed(t, f, kernel.Accounts, account)
			if got := page(t, accounts.New(f.Kernel), accounts.View{}).Sides[0].Groups[0].Rows[0].Checked; !got.Equal(test.want) {
				t.Errorf("checked on %v, want %v", got, test.want)
			}
		})
	}
}
