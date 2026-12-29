// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
)

func TestWhichConcernsMoneySettles(t *testing.T) {
	for kind, want := range map[accounts.ConcernKind]bool{
		accounts.Overdrawn: true, accounts.OverLimit: true, accounts.WillRunShort: true,
		accounts.OtherCurrency: false, accounts.NoRate: false, accounts.Overbooked: false, accounts.Unfinished: false, accounts.Spare: false,
	} {
		if got := kind.NeedsMoney(); got != want {
			t.Errorf("%s: %v", kind, got)
		}
	}
}
