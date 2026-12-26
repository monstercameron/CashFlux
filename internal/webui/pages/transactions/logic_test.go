// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestWordsPreservesReview(t *testing.T) {
	for _, w := range []transactions.Waiting{transactions.AllWaiting, transactions.TransfersOnly} {
		out := words(transactions.View{Review: w})
		if out[reviewKey] != string(w) {
			t.Errorf("words(Review=%q): got review=%q", w, out[reviewKey])
		}
		roundTrip := lookOf(out, false).view()
		if roundTrip.Review != w {
			t.Errorf("round-trip Review=%q: got %q", w, roundTrip.Review)
		}
	}
}

func TestSumTextUsesAnswerCase(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	usd := func(minor int64) kernel.Total { return kernel.Total{Amount: money.New(minor, "USD")} }

	cases := []struct {
		name string
		ans  transactions.Answer
		want string
	}{
		{"both", transactions.Answer{Case: transactions.SpentAndIn, Spent: usd(25_00), In: usd(100_00)}, "$25.00 spent, $100.00 came in"},
		{"found out", transactions.Answer{Case: transactions.FoundSpent, Spent: usd(10_00)}, "$10.00 spent"},
		{"only in", transactions.Answer{Case: transactions.OnlyIn, In: usd(40_00)}, "$40.00 came in"},
		{"back", transactions.Answer{Case: transactions.CameBack, Back: usd(12_00)}, "$12.00 came back"},
		{"moved", transactions.Answer{Case: transactions.OnlyMoved, Moved: usd(50_00)}, "$50.00 moved"},
		{"account out and in", transactions.Answer{Case: transactions.OneAccount, Out: usd(30_00), In: usd(80_00)}, "$30.00 spent, $80.00 came in"},
		{"missing rate", transactions.Answer{Case: transactions.OnlySpent, Spent: usd(10_00), Missing: []string{"CHF"}}, "$10.00 spent, without CHF"},
		{"uncounted", transactions.Answer{Case: transactions.Uncounted, Spent: usd(99_00)}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sumText(ctx, tc.ans); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if tc.name == "uncounted" && strings.Contains(sumText(ctx, tc.ans), "99") {
				t.Errorf("uncounted should not print amount based on non-zero Spent")
			}
		})
	}
}
