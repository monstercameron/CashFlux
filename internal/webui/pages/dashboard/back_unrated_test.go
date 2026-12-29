// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package dashboard

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestComesToMoneyBackWithoutRate(t *testing.T) {
	usd := func(minor int64) kernel.Total { return kernel.Total{Amount: money.New(minor, "USD")} }
	unrated := kernel.Total{Amount: money.Zero("USD"), Missing: []string{"CHF"}}
	for _, tc := range []struct {
		name string
		ans  transactions.Answer
		key  string
	}{
		{"came back known rates", transactions.Answer{Case: transactions.CameBack, Count: 2, Back: usd(20_00)}, "web.dashboard.view.back"},
		{"came back missing rate", transactions.Answer{Case: transactions.CameBackKnown, Count: 2, Back: usd(20_00), Spent: unrated}, "web.dashboard.view.back-only"},
		{"found back known rates", transactions.Answer{Case: transactions.FoundBack, Count: 2, Back: usd(20_00)}, "web.dashboard.view.back"},
		{"found back missing rate", transactions.Answer{Case: transactions.FoundBackKnown, Count: 2, Back: usd(20_00), Spent: unrated}, "web.dashboard.view.back-only"},
		{"event back known rates", transactions.Answer{Case: transactions.OneEvent, Count: 2, Back: usd(20_00)}, "web.dashboard.view.back"},
		{"event back missing rate", transactions.Answer{Case: transactions.OneEvent, Count: 2, Back: usd(20_00), Spent: unrated}, "web.dashboard.view.back-only"},
		{"budget back missing rate", transactions.Answer{Case: transactions.OneBudget, Count: 2, Back: usd(20_00), Spent: unrated}, "web.dashboard.view.back-only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := comesTo(tc.ans)
			if got == nil || got.Key != tc.key {
				t.Errorf("got %+v, want key %q", got, tc.key)
			}
		})
	}
}
