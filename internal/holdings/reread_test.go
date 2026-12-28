// SPDX-License-Identifier: MIT

package holdings

import (
	"math"
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// Two shares for $900.00 and one for $100.00, now $500.00 each. One was sold for $700.00.
func older() (domain.Holding, domain.RealizedSale) {
	h := domain.Holding{ID: "h", Shares: 3, CostBasisMinor: 1000_00, CurrentPriceMinorPerShare: 500_00,
		Lots: []domain.Lot{{ID: "a", Date: day(2023, 1, 1), Shares: 2, CostBasisMinor: 900_00}, {ID: "b", Date: day(2025, 1, 1), Shares: 1, CostBasisMinor: 100_00}}}
	closed := h
	s := domain.RealizedSale{ID: "s", Shares: 1, ProceedsMinor: 700_00, BasisMinor: 450_00, GainMinor: 250_00, LongTermGainMinor: 250_00,
		SaleDetails: domain.SaleDetails{Entered: "USD", Closed: &closed, Used: []domain.SoldLot{{LotID: "a", BasisMinor: 450_00, ProceedsMinor: 700_00, LeftMinor: 450_00}}}}
	return h, s
}

func TestReread(t *testing.T) {
	for _, c := range []struct {
		then, to string
		factor   float64
	}{{"USD", "EUR", 1}, {"USD", "JPY", 0.01}, {"USD", "KWD", 10}, {"JPY", "KWD", 1000}, {"JPY", "JPY", 1}} {
		h, s := older()
		of := func(minor int64) int64 { return int64(math.Round(float64(minor) * c.factor)) } // float: these are exact
		got, err := Reread(h, c.then, c.to, nil)
		if err != nil || got.Currency != c.to || got.CostBasisMinor != of(1000_00) || got.Lots[0].CostBasisMinor != of(900_00) || got.Lots[1].CostBasisMinor != of(100_00) {
			t.Errorf("%+v: %+v, %v", c, got, err)
		}
		p, err := Read(got, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if value, _, err := p.Value(); err != nil || value.Amount != of(1500_00) || *p.Cost != of(1000_00) || p.Differ {
			t.Errorf("%+v: worth %v, cost %v, %v", c, value, *p.Cost, err)
		}
		sale, err := RereadSale(s, c.then, c.to, nil)
		if err != nil || sale.Currency != c.to || sale.Entered != "" || sale.ProceedsMinor != of(700_00) || sale.GainMinor != of(250_00) || sale.LongTermGainMinor != of(250_00) || sale.ShortTermGainMinor != 0 {
			t.Errorf("%+v: %+v, %v", c, sale, err)
		}
		if u := sale.Used[0]; u.BasisMinor != of(450_00) || u.ProceedsMinor != of(700_00) || u.LeftMinor != of(450_00) || !reflect.DeepEqual(*sale.Closed, got) {
			t.Errorf("%+v: %+v, closed %+v", c, u, sale.Closed)
		}
		if again, first := older(); !reflect.DeepEqual(again, h) || !reflect.DeepEqual(first, s) {
			t.Error("it changed what it was given")
		}
	}
	big := domain.Holding{ID: "h", Shares: 1, CostBasisMinor: math.MaxInt64}
	if _, err := Reread(big, "JPY", "KWD", nil); err == nil {
		t.Error("a cost that does not fit was accepted")
	}
	if _, err := RereadSale(domain.RealizedSale{ID: "s", ProceedsMinor: math.MaxInt64}, "JPY", "KWD", nil); err == nil {
		t.Error("a sale that does not fit was accepted")
	}
}

// Whatever is rounded off: the purchases add up to what they did, the gain is what the sale brought less its cost,
// its two parts add up to it, and so do the shares that it used.
func TestRandomReread(t *testing.T) {
	rnd := rand.New(rand.NewPCG(2, 6))
	codes := []string{"JPY", "USD", "KWD"}
	for range 3000 {
		then, to := codes[rnd.IntN(3)], codes[rnd.IntN(3)]
		h := domain.Holding{ID: "h", CurrentPriceMinorPerShare: 1 + rnd.Int64N(1e6)}
		for i := range 1 + rnd.IntN(5) {
			lot := domain.Lot{ID: strconv.Itoa(i), Date: day(2020+i, 1, 1), Shares: float64(1 + rnd.IntN(90)), CostBasisMinor: rnd.Int64N(1e6)}
			h.Lots, h.Shares, h.CostBasisMinor = append(h.Lots, lot), h.Shares+lot.Shares, h.CostBasisMinor+lot.CostBasisMinor
		}
		if rnd.IntN(2) == 0 { // shares without a day
			h.Shares, h.CostBasisMinor = h.Shares+3, h.CostBasisMinor+rnd.Int64N(1e6)
		}
		before := read(t, h)
		sale, err := before.Sell(1+quantity.Decimal(rnd.Int64N(int64(before.Shares))), rnd.Int64N(1e6), day(2026, 1, 1), OldestFirst)
		if err != nil {
			t.Fatal(err)
		}
		s := domain.RealizedSale{ID: "s", ProceedsMinor: sale.Gain + sale.Cost, BasisMinor: sale.Cost, GainMinor: sale.Gain, LongTermGainMinor: sale.Long,
			ShortTermGainMinor: sale.Short + sale.Undated, SaleDetails: domain.SaleDetails{UndatedGainMinor: sale.Undated, Used: sale.Lots()}}

		again, err := Reread(h, then, to, nil)
		if err != nil {
			t.Fatal(err)
		}
		p, err := Read(again, "", nil)
		if err != nil || p.Differ || p.Cost == nil || *p.Cost != again.CostBasisMinor {
			t.Fatalf("%s to %s: %+v was %+v, %v", then, to, again, h, err)
		}
		sold, err := RereadSale(s, then, to, nil)
		if err != nil {
			t.Fatal(err)
		}
		var cost, brought int64
		for _, used := range sold.Used {
			cost, brought = cost+used.BasisMinor, brought+used.ProceedsMinor
		}
		if sold.GainMinor != sold.ProceedsMinor-sold.BasisMinor || sold.LongTermGainMinor+sold.ShortTermGainMinor != sold.GainMinor || cost != sold.BasisMinor || brought != sold.ProceedsMinor {
			t.Fatalf("%s to %s: %+v was %+v", then, to, sold, s)
		}
	}
}
