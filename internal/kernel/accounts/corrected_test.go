// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// What corrections made of a balance is told apart from money that came in or went out, and says "less" of an account
// and "more to pay" of a debt with the same sign, whichever way the debt is stored.
func TestACorrectionOfThisMonthIsNamed(t *testing.T) {
	negative := debt("negative", "Negative", domain.TypeCreditCard, domain.LiabilityNegativeOwed)
	negative.OpeningBalance = usd(-100_00)
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, asset("wallet", "Wallet", domain.TypeCash), negative,
		debt("positive", "Positive", domain.TypeCreditCard, domain.LiabilityPositiveOwed))
	api := accounts.New(f.Kernel)
	for id, owed := range map[string]bool{"wallet": false, "negative": true, "positive": true} {
		if got := details(t, api, id, 1).Corrected; !got.IsZero() {
			t.Errorf("%s: %v corrected before anybody did", id, got)
		}
		for _, now := range []struct{ target, corrected int64 }{{120_00, 20_00}, {70_00, -30_00}} {
			if owed {
				now.corrected = -now.corrected
			}
			receipt, err := api.SetBalance(t.Context(), id, accounts.BalanceUpdate{EntryID: kernel.NewID(), Target: usd(now.target), Owed: owed, Description: "Correction"})
			if err != nil {
				t.Fatal(err)
			}
			got := details(t, api, id, 1)
			if got.Corrected != usd(now.corrected) || !got.In.IsZero() || !got.Out.IsZero() || got.LeftOut != 0 {
				t.Errorf("%s set to %d: corrected by %v, in %v, out %v, %d left out", id, now.target, got.Corrected, got.In, got.Out, got.LeftOut)
			}
			if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if got := details(t, api, id, 1).Corrected; !got.IsZero() {
				t.Errorf("%s: %v corrected after Undo", id, got)
			}
		}
	}
}
