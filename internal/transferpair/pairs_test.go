// SPDX-License-Identifier: MIT

package transferpair

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestPairs(t *testing.T) {
	card := domain.Account{ID: "card", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed}
	rows := []domain.Transaction{
		// Two equal transfers on one day, without a group.
		side("o1", "chk", "sav", "", usd(-50)), side("i1", "sav", "chk", "", usd(50)),
		side("o2", "chk", "sav", "", usd(-50)), side("i2", "sav", "chk", "", usd(50)),
		// Both sides of a payment to this card are below zero.
		side("c2", "card", "chk", "g", usd(-70)), side("c1", "chk", "card", "g", usd(-70)),
		side("alone", "chk", "sav", "h", usd(-9)),
		{ID: "shop", AccountID: "chk", Amount: usd(-50), Date: moved},
	}
	want := []string{"c1 c2", "o1 i1", "o2 i2"}
	for range 2 {
		var got []string
		for _, p := range NewSides(rows, currency.Rates{Base: "USD"}, card).Pairs() {
			got = append(got, p.From.ID+" "+p.To.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
		slices.Reverse(rows)
	}
}
