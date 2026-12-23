// SPDX-License-Identifier: MIT

package afford

import (
	"math/rand/v2"
	"testing"
)

// Whatever a household has, something dearer is never easier to afford: it leaves less, it fits only where
// the cheaper one does, and never in an earlier month (#346).
func TestADearerPurchaseIsNeverEasier(t *testing.T) {
	r := rand.New(rand.NewPCG(346, 1))
	stops, waits, never := 0, 0, 0
	month := func(m int) int {
		if m == Never {
			return MaxMonths + 1
		}
		return m
	}
	for range 20_000 {
		q := Question{Price: r.Int64N(20_000), Now: r.Int64N(20_000) - 5_000, Usual: r.Int64N(1_200) - 200, Keep: r.Int64N(4_000), Months: r.IntN(24)}
		for range r.IntN(4) {
			q.Goals = append(q.Goals, Goal{Each: r.Int64N(900), Left: r.Int64N(9_000), Wait: r.IntN(12)})
		}
		cheap, err := Ask(q)
		if err != nil {
			t.Fatal(err)
		}
		dearer := q
		dearer.Price += 1 + r.Int64N(3_000)
		dear, err := Ask(dearer)
		if err != nil {
			t.Fatal(err)
		}
		if dear.Left != cheap.Left-(dearer.Price-q.Price) || dear.Fits && !cheap.Fits || month(dear.First) < month(cheap.First) || month(dear.Next) < month(cheap.Next) {
			t.Fatalf("%+v: %+v, and for %d: %+v", q, cheap, dearer.Price, dear)
		}
		if cheap.Fits && !dear.Fits {
			stops++
		}
		if month(dear.Next) > month(cheap.Next) && dear.Next != Never {
			waits++
		}
		if dear.Next == Never && cheap.Next != Never {
			never++
		}
	}
	if min(stops, waits, never) < 50 {
		t.Errorf("only %d no longer fit, %d fit later and %d never", stops, waits, never)
	}
}
