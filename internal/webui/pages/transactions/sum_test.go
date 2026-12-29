// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The sentence that nothing counts names how many are chosen, not how many of them are left out,
// and omits "does not count as spending" when a missing exchange rate is why nothing totaled.
func TestSumTextNamesEveryChosenOne(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	usd := func(minor int64) kernel.Total { return kernel.Total{Amount: money.New(minor, "USD")} }

	for name, c := range map[string]struct {
		sum  transactions.Answer
		want string
	}{
		"one left out":                        {transactions.Answer{Case: transactions.Uncounted, Count: 1, Uncounted: 1}, "1 chosen, does not count as spending"},
		"one paid back in full":               {transactions.Answer{Case: transactions.Uncounted, Count: 1}, "1 chosen, does not count as spending"},
		"one left out, one paid back in full": {transactions.Answer{Case: transactions.Uncounted, Count: 2, Uncounted: 1}, "2 chosen, none counts as spending"},
		"one left out, one later":             {transactions.Answer{Case: transactions.Uncounted, Count: 2, Uncounted: 2}, "2 chosen, none counts as spending"},
		"one left out, one in francs":         {transactions.Answer{Case: transactions.Uncounted, Count: 2, Uncounted: 1, Missing: []string{"CHF"}}, "1 not counted, without CHF"},
		"one in francs":                       {transactions.Answer{Case: transactions.Uncounted, Count: 1, Missing: []string{"CHF"}}, "without CHF"},
		"one paid back in full, one in CHF":   {transactions.Answer{Case: transactions.Uncounted, Count: 2, Missing: []string{"CHF"}}, "without CHF"},
		"spent with two not counted":          {transactions.Answer{Case: transactions.OnlySpent, Count: 3, Spent: usd(12_00), Uncounted: 2}, "$12.00 spent, 2 not counted"},
		"back with missing rate":              {transactions.Answer{Case: transactions.CameBackKnown, Count: 2, Back: usd(20_00), Missing: []string{"CHF"}}, "$20.00 came back, without CHF"},
		"found back with missing rate":        {transactions.Answer{Case: transactions.FoundBackKnown, Count: 2, Back: usd(20_00), Missing: []string{"CHF"}}, "$20.00 came back, without CHF"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := sumText(ctx, c.sum); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
