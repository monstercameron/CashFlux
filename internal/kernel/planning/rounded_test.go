// SPDX-License-Identifier: MIT

package planning

import (
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestTheStepOfAnEstimate(t *testing.T) {
	for _, c := range []struct {
		amount money.Money
		want   int64
	}{
		{usd(0), 100}, {usd(99999), 100}, {usd(100000), 10000}, {usd(9999999), 10000}, {usd(10000000), 100000}, {usd(-10000000), 100000},
		{usd(999999999), 100000}, {usd(1000000000), 1000000}, {usd(math.MinInt64), 1e15},
		{money.New(99999, "JPY"), 100}, {money.New(100000, "JPY"), 1000}, {money.New(150000000, "JPY"), 100000},
	} {
		if got := stepFor(c.amount, nil); got != money.New(c.want, c.amount.Currency) {
			t.Errorf("%v: %v", c.amount, got)
		}
	}
}

// What is shown has to add up, a gain may not become a loss, and nothing may grow at 0%.
func TestTheRoundedPartsAddUp(t *testing.T) {
	near := func(all ...*money.Money) {
		for _, amount := range all {
			var err error
			if *amount, err = toStep(*amount, usd(100000), money.RoundHalfAwayFromZero); err != nil {
				t.Fatal(err)
			}
		}
	}
	for now := int64(0); now < 300000; now += 24900 {
		for added := int64(0); added < 300000; added += 24900 {
			for growth := -now; growth < 300000; growth += 24900 {
				then := Then{Total: usd(now + added + growth), Now: usd(now), Added: usd(added), Growth: usd(growth)}
				if err := then.round(near); err != nil {
					t.Fatal(err)
				}
				if then.Now.Amount+then.Added.Amount+then.Growth.Amount != then.Total.Amount {
					t.Fatalf("%d, %d and %d: %+v", now, added, growth, then)
				}
				for _, part := range []struct{ exact, shown int64 }{{now, then.Now.Amount}, {added, then.Added.Amount}, {growth, then.Growth.Amount}, {now + added + growth, then.Total.Amount}} {
					if part.shown%100000 != 0 || max(part.shown-part.exact, part.exact-part.shown) > 150000 ||
						part.exact >= 0 && part.shown < 0 || part.exact <= 0 && part.shown > 0 {
						t.Fatalf("%d, %d and %d: %d is shown as %d in %+v", now, added, growth, part.exact, part.shown, then)
					}
				}
			}
		}
	}
}

// Savings of $450 are not nothing, and an amount at the edge is refused and not cut.
func TestSmallAndHugeEstimates(t *testing.T) {
	_, api := setup(t, pension(45049))
	got := must(api.Retirement(t.Context(), some(nest(some(2026), nil))))(t)
	if got.Step != usd(100) || got.End != usd(45000) || got.Now.Amount != usd(45049) || got.Years[0].Amount != usd(45049) {
		t.Errorf("%+v", got)
	}
	if _, err := toStep(usd(math.MaxInt64), usd(1000), money.RoundHalfAwayFromZero); err == nil {
		t.Error("rounded beyond what an amount can be")
	}
}
