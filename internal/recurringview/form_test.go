// SPDX-License-Identifier: MIT

package recurringview

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestAmountCurrency(t *testing.T) {
	accounts := []domain.Account{{ID: "euro", Currency: "EUR"}, {ID: "yen", Currency: "JPY"}, {ID: "none"}}
	for name, tc := range map[string]struct{ item, itemAccount, account, want string }{
		"new, no account":            {"", "", "", "USD"},
		"new, foreign account":       {"", "", "euro", "EUR"},
		"new, account without one":   {"", "", "none", "USD"},
		"kept with its account":      {"USD", "euro", "euro", "USD"},
		"kept without an account":    {"EUR", "", "", "EUR"},
		"moved to another account":   {"EUR", "euro", "yen", "JPY"},
		"taken off its account":      {"EUR", "euro", "", "EUR"},
		"moved to a deleted account": {"EUR", "euro", "gone", "EUR"},
	} {
		if got := AmountCurrency(tc.item, tc.itemAccount, tc.account, accounts, "USD"); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}
