// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTransferFormDefaultFromID(t *testing.T) {
	usd := money.New(1000, "USD")
	eur := money.New(1000, "EUR")
	form := accounts.TransferForm{
		Accounts: []accounts.TransferChoice{
			{AccountID: "card", Kind: accountkind.Cards, Balance: &usd},
			{AccountID: "eur-cash", Kind: accountkind.Cash, Balance: &eur},
			{AccountID: "to", Kind: accountkind.Cash, Balance: &usd},
			{AccountID: "usd-cash", Kind: accountkind.Cash, Balance: &usd},
		},
	}
	if got := form.DefaultFromID("to", "USD"); got != "usd-cash" {
		t.Fatalf("DefaultFromID = %q, want usd-cash", got)
	}
	if got := form.DefaultFromID("to", "GBP"); got != "" {
		t.Fatalf("DefaultFromID(GBP) = %q, want empty", got)
	}
}
