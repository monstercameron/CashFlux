// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/money"
)

// When account balances together exceed what int64 can hold, the page says that the amounts are too
// large to add up rather than asking the person to try again.
func TestTotalsThatOverflowSaySo(t *testing.T) {
	count := int(math.MaxInt64/money.MaxKept) + 2
	list := make([]domain.Account, count)
	for i := range list {
		list[i] = asset(fmt.Sprintf("big-%d", i), fmt.Sprintf("Big %d", i), domain.TypeSavings, money.MaxKept)
	}
	app, api := household(t, list...)
	app.Broken("totals exceed int64", integrity.CheckNetWorth)
	s := open(t, app, api, "/accounts")
	s.WaitFor("the overflow notice", has(s, "The amounts are too large to add up."))
	if strings.Contains(s.Text(), "Please try again") {
		t.Fatalf("overflow notice still says Please try again:\n%s", s.Text())
	}
}
