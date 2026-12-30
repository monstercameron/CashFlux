// SPDX-License-Identifier: MIT

package holdings

import (
	"errors"
	"math/rand/v2"
	"strconv"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// Three shares for $90 and one for $60, and one more without a day for $30.
func bought(t *testing.T) Position {
	t.Helper()
	return read(t, domain.Holding{Shares: 5, CostBasisMinor: 180_00, Lots: []domain.Lot{
		{ID: "a", Date: day(2024, 1, 1), Shares: 3, CostBasisMinor: 90_00}, {ID: "b", Date: day(2025, 1, 1), Shares: 1, CostBasisMinor: 60_00}}})
}

func TestIsSplit(t *testing.T) {
	for name, c := range map[string]struct {
		shares string
		cost   *int64
		want   bool
	}{
		"two for one":                    {"10", amount(180_00), true},
		"three for two":                  {"7.5", amount(180_00), true},
		"one for five":                   {"1", amount(180_00), true},
		"the cost of one share, rounded": {"15", amount(180_07), true},
		"off by more than rounding":      {"10", amount(180_07), false},
		"rounded, and no multiple":       {"7.5", amount(180_01), false},
		"some were bought":               {"10", amount(400_00), false},
		"some were sold":                 {"3", amount(90_00), false},
		"the same number":                {"5", amount(180_00), false},
		"nobody says what they cost":     {"10", nil, false},
		"nothing is left":                {"0", amount(180_00), false},
	} {
		if got := bought(t).IsSplit(number(t, c.shares), c.cost); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	for name, h := range map[string]domain.Holding{
		"without a dated purchase": {Shares: 5, CostBasisMinor: 180_00},
		"for nothing":              {Shares: 5, HoldingDetails: domain.HoldingDetails{CostKnown: true}, Lots: []domain.Lot{{ID: "a", Date: day(2024, 1, 1), Shares: 5}}},
	} {
		if p := read(t, h); p.IsSplit(number(t, "10"), p.Cost) {
			t.Errorf("%s: it counts as a split", name)
		}
	}
}

func TestSplit(t *testing.T) {
	p := bought(t)
	twice, err := p.Split(number(t, "10"))
	if err != nil || twice.Purchases[0].Shares != 6*quantity.One || twice.Purchases[1].Shares != 2*quantity.One || twice.Undated.Shares != 2*quantity.One {
		t.Fatalf("%+v, %v", twice, err)
	}
	if twice.Purchases[0].Cost != 90_00 || twice.Purchases[1].Cost != 60_00 || twice.Undated.Cost != 30_00 || *twice.Cost != 180_00 || !twice.Purchases[1].Day.Equal(day(2025, 1, 1)) {
		t.Errorf("%+v", twice)
	}
	if p.Purchases[0].Shares != 3*quantity.One {
		t.Error("it changed the position that it was given")
	}
	for shares, of := range map[string]Position{"0": p, "10": {Differ: true, Shares: 1}, "0.00000001": p} {
		if _, err := of.Split(number(t, shares)); !errors.Is(err, ErrNothing) {
			t.Errorf("%s shares: %v", shares, err)
		}
	}
}

// Whatever the numbers: no share and no cent appears or disappears, every purchase keeps its day and its cost, and
// the holding is the same after it was stored.
func TestRandomSplits(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 6))
	for range 2000 {
		h := domain.Holding{ID: "h"}
		for i := range 1 + rnd.IntN(5) {
			h.Lots = append(h.Lots, domain.Lot{ID: strconv.Itoa(i), Date: day(2020+i, 1, 1), Shares: float64(1+rnd.IntN(90_000)) / 1000, CostBasisMinor: 1 + rnd.Int64N(1e7)})
		}
		p := read(t, h)
		p.Shares, p.Undated, p.Differ = p.Bought, Purchase{}, false
		if err := p.addUp(); err != nil {
			t.Fatal(err)
		}
		shares := quantity.Decimal(rnd.Int64N(int64(p.Shares)*20) + int64(quantity.One))
		next, err := p.Split(shares)
		if err != nil {
			t.Fatalf("%v into %v: %v", p.Shares, shares, err)
		}
		var sum quantity.Decimal
		for i, lot := range next.Purchases {
			sum += lot.Shares
			if was := p.Purchases[i]; lot.Cost != was.Cost || !lot.Day.Equal(was.Day) || lot.ID != was.ID {
				t.Fatalf("%+v was %+v", lot, was)
			}
		}
		if sum != shares || next.Shares != shares || next.Bought != shares || *next.Cost != *p.Cost {
			t.Fatalf("%v shares for %d, want %v for %d", sum, *next.Cost, shares, *p.Cost)
		}
		stored, err := next.Write(h)
		if err != nil {
			t.Fatal(err)
		}
		if again := read(t, stored); !same(again, next) {
			t.Fatalf("stored and read again it is %+v, want %+v", again, next)
		}
	}
}
