// SPDX-License-Identifier: MIT

package txnlinks

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func splitEntry(amount int64, lines ...int64) domain.Transaction {
	t := domain.Transaction{ID: "t", Amount: money.New(amount, "USD")}
	for _, line := range lines {
		t.Splits = append(t.Splits, domain.CategorySplit{CategoryID: "c", Amount: money.New(line, "USD")})
	}
	return t
}

func TestASplitFollowsANewAmount(t *testing.T) {
	for name, c := range map[string]struct {
		in   domain.Transaction
		to   int64
		want []int64
	}{
		"no split":                         {splitEntry(-100), -50, nil},
		"the same proportions":             {splitEntry(-18226, -9113, -9113), -8842, []int64{-4421, -4421}},
		"to the cent":                      {splitEntry(-300, -100, -100, -100), -100, []int64{-34, -33, -33}},
		"the other way":                    {splitEntry(-300, -100, -200), 150, []int64{50, 100}},
		"nothing":                          {splitEntry(-300, -100, -200), 0, []int64{0, 0}},
		"after nothing":                    {splitEntry(0, 0, 0), -101, []int64{-51, -50}},
		"lines that did not add up do now": {splitEntry(-8842, -9113, -9113), -8842, []int64{-4421, -4421}},
	} {
		before := splitEntry(c.in.Amount.Amount)
		before.Splits = append(before.Splits, c.in.Splits...)
		got, err := WithAmount(c.in, money.New(c.to, "USD"))
		if err != nil || got.Amount.Amount != c.to || !got.SplitsReconcile() || len(got.Splits) != len(c.want) {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
		for i, line := range got.Splits {
			if line.Amount.Amount != c.want[i] {
				t.Errorf("%s: %+v, want %v", name, got.Splits, c.want)
			}
			if c.in.Splits[i] != before.Splits[i] {
				t.Errorf("%s: the entry that was handed over changed", name)
			}
		}
	}
	if _, err := WithAmount(splitEntry(0, math.MinInt64, -1), money.New(1, "USD")); err == nil {
		t.Error("lines that are more than any amount were shared out")
	}
}

// The lines are shared out as money.Allocate does it.
func TestASplitFollowsAsAllocateDoes(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) // #nosec G404 -- repeatable test data
	for range 2000 {
		sign := int64(1 - 2*r.IntN(2))
		weights, lines := make([]int64, 1+r.IntN(6)), []int64{}
		for i := range weights {
			weights[i] = 1 + r.Int64N(1+r.Int64N(1_000_000))
			lines = append(lines, sign*weights[i])
		}
		to := sign * r.Int64N(1_000_000)
		want, err := money.Allocate(to, weights)
		if err != nil {
			t.Fatal(err)
		}
		got, err := WithAmount(splitEntry(0, lines...), money.New(to, "USD"))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range got.Splits {
			if line.Amount.Amount != want[i] {
				t.Fatalf("%v to %d: %+v, want %v", lines, to, got.Splits, want)
			}
		}
	}
}
