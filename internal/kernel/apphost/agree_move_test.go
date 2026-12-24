// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestAMovedHoldingChangesNoWorth moves holdings between the accounts of many households. Net worth, with its
// history, and the page of accounts are the same before and after (#630).
func TestAMovedHoldingChangesNoWorth(t *testing.T) {
	moved := 0
	for seed := range uint64(40) {
		a := &anyone{t: t, state: seed + 630, seen: map[string]int{}, about: fmt.Sprintf("seed %d", seed), Fixture: kerneltest.New(t, func(c *kernel.Config) {
			c.Reactions, c.Invariants = reactions(), invariants()
		})}
		a.write()
		places := []string{"a3", "b", "c", "d"}
		for i, id := range places[1:] {
			code := one(a, "USD", "EUR", "JPY")
			kerneltest.Seed(t, a.Fixture, kernel.Accounts, domain.Account{ID: id, Name: fmt.Sprint("Broker ", i), OwnerID: one(a, domain.GroupOwnerID, "ana"), Class: domain.ClassAsset,
				Type: one(a, domain.TypeInvestment, domain.TypeRetirement, domain.TypeCrypto), Currency: code, OpeningBalance: money.New(int64(a.roll(400_000)), code), BalanceAsOf: a.march(1, 18)})
		}
		for i := range 4 {
			h := domain.Holding{ID: fmt.Sprint("h", i), AccountID: one(a, places...), Name: fmt.Sprint("Fund ", i), Shares: float64(1 + a.roll(50)), // float: how shares are saved
				CurrentPriceMinorPerShare: int64(a.roll(9_000)), CostBasisMinor: int64(a.roll(90_000)), PriceAsOf: a.march(1, 10)}
			h.Currency = one(a, "USD", "EUR", "JPY")
			kerneltest.Seed(t, a.Fixture, kernel.Holdings, h)
		}
		pages := func() [2]any {
			worth, err := networth.New(a.Kernel).Page(t.Context(), networth.View{Months: 6, Adjustment: corrected})
			read(a, worth, err)
			list, err := accounts.New(a.Kernel).Page(t.Context(), accounts.View{})
			return [2]any{worth, read(a, list, err)}
		}
		api := investments.New(a.Kernel)
		for i := range 4 {
			before, id, to := pages(), fmt.Sprint("h", i), one(a, places...)
			form, err := api.Form(t.Context(), id)
			edit := *read(a, form, err).Edit
			stays := edit.AccountID == to
			edit.AccountID = to
			if _, err := api.Edit(t.Context(), edit); err == nil && !stays {
				moved++
			}
			if after := pages(); !reflect.DeepEqual(before, after) {
				t.Fatalf("%s: moving %s to %s changed\n%+v\nto\n%+v", a.about, id, to, before, after)
			}
		}
	}
	if moved < 20 {
		t.Errorf("%d moves say little", moved)
	}
}
