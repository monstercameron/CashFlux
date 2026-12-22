// SPDX-License-Identifier: MIT

package smartengine

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// A card of $5,000 without a recorded rate may cost 0% or 30%. While it is not known, nobody can say
// when the debt is gone, or which card to pay first.
func TestDebtAdviceNeedsEveryRate(t *testing.T) {
	card := func(id string, owed int64, minimum int64) domain.Account {
		a := acct(id, id, domain.TypeCreditCard, -owed, ref)
		a.MinPayment = usd(minimum)
		return a
	}
	advice := []string{"SMART-AL5", "SMART-G15", "SMART-P8"}
	in := baseInput().withBaseline(500_000, 450_000)
	in.Accounts = []domain.Account{card("Blue", 500_000, 10_000), card("Red", 200_000, 5_000).WithRateAPR(22)}
	for _, code := range advice {
		if got, ok := findInsight(Run(in, enable(code)), code); ok {
			t.Errorf("without the rate of the blue card: %q: %q", got.Title, got.Detail)
		}
	}
	in.Accounts[0] = in.Accounts[0].WithRateAPR(29)
	for _, code := range advice {
		if _, ok := findInsight(Run(in, enable(code)), code); !ok {
			t.Errorf("%s says nothing with every rate known", code)
		}
	}
}

func TestInterestIsRoundedOnce(t *testing.T) {
	for _, tt := range []struct {
		minor int64
		pct   float64
		parts int64
		want  int64
	}{
		{500_000, 21.99, 12, 9_163}, // 91.625
		{5_000, 0.57, 1, 29},        // 0.285, which a binary fraction puts just below
		{-5_000, 0.57, 1, -29},
		{100_000, 5.2, 52, 100},
		{100_000, 5, 0, 0},
	} {
		if got := interest(tt.minor, tt.pct, tt.parts); got != tt.want {
			t.Errorf("interest(%d, %v, %d) = %d, want %d", tt.minor, tt.pct, tt.parts, got, tt.want)
		}
	}
}
