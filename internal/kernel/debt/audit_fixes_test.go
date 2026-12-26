// SPDX-License-Identifier: MIT

package debt

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

func TestNeededReturnsOverflowInsteadOfLooping(t *testing.T) {
	b := &books{
		base: "USD",
		planned: []kernelread.PlannedDebt{{
			Account: domain.Account{ID: "huge", Name: "Huge", Currency: "USD"},
			InBase:  payoff.Debt{ID: "huge", Name: "Huge", Balance: math.MaxInt64 / 2, MinPayment: 1, AprPercent: 1000},
		}},
	}
	if _, err := b.needed(0, payoff.Avalanche); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("needed() err = %v, want money.ErrOverflow", err)
	}
}

func TestWayHandlesMinInt64(t *testing.T) {
	if _, _, err := way(math.MinInt64); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("way(MinInt64) err = %v, want money.ErrOverflow", err)
	}
	w, size, err := way(-250)
	if err != nil || w != Less || size != 250 {
		t.Fatalf("way(-250) = (%q, %d, %v), want (%q, 250, nil)", w, size, err, Less)
	}
}

func TestCombineWithAheadDoesNotPanic(t *testing.T) {
	today := time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC)
	first := time.Date(2027, time.January, 5, 0, 0, 0, 0, time.UTC)
	rate, err := money.ParseRate("0.10")
	if err != nil {
		t.Fatalf("ParseRate: %v", err)
	}
	count := 24
	b := &books{
		Debts: &kernelread.Debts{Today: today},
		base:  "USD",
		saved: kernelread.DebtPlan{Extra: 100_00, Strategy: payoff.Avalanche},
		planned: []kernelread.PlannedDebt{
			{
				Account: domain.Account{ID: "a", Name: "Card A", Currency: "USD"},
				Terms:   repay.Terms{First: first, Day: 5},
				InBase:  payoff.Debt{ID: "a", Name: "Card A", Balance: 1_000_00, MinPayment: 50_00, AprPercent: 20, Ahead: 25_00},
			},
			{
				Account: domain.Account{ID: "b", Name: "Card B", Currency: "USD"},
				Terms:   repay.Terms{First: first, Day: 5},
				InBase:  payoff.Debt{ID: "b", Name: "Card B", Balance: 2_000_00, MinPayment: 80_00, AprPercent: 18, Ahead: 40_00},
			},
		},
	}
	got, err := b.combine(Offer{AccountIDs: []string{"a", "b"}, Rate: &rate, Count: &count})
	if err != nil {
		t.Fatalf("combine: %v", err)
	}
	if !got.Ready {
		t.Fatal("expected Ready=true")
	}
}
