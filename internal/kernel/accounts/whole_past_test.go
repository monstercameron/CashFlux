// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A house has no entries. Its whole past begins on the day that somebody first said what it is worth, and is never
// shorter than its last six months.
func TestTheWholePastBeginsWhenTheAccountIsFirstKnown(t *testing.T) {
	f := kerneltest.New(t)
	known := f.Today().AddDate(0, -8, 0)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "house", Name: "House", Type: domain.TypeProperty, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID,
		Currency: "USD", OpeningBalance: money.New(300_000_00, "USD"), BalanceAsOf: known})
	for months, first := range map[int]string{6: f.Today().AddDate(0, -6, 0).Format("2006-01-02"), 0: known.Format("2006-01-02")} {
		d, err := accounts.New(f.Kernel).Details(t.Context(), "house", months)
		if err != nil {
			t.Fatal(err)
		}
		if got := d.Past[0].Day.Format("2006-01-02"); got != first {
			t.Errorf("over %d months the past begins on %s, not on %s", months, got, first)
		}
	}
}
