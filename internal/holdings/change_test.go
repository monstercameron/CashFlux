// SPDX-License-Identifier: MIT

package holdings

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

func amount(n int64) *int64 { return &n }

// same compares two positions; a list without purchases is the same whether or not it was made.
func same(a, b Position) bool {
	if len(a.Purchases)+len(b.Purchases) == 0 {
		a.Purchases, b.Purchases = nil, nil
	}
	return reflect.DeepEqual(a, b)
}

// A purchase adds shares and what they cost (#624).
func TestReplace(t *testing.T) {
	p := example(t)
	bought := Purchase{ID: "x", Day: day(2025, 5, 5), Shares: number(t, "2.5"), Cost: 5000, Known: true}
	more, err := p.Replace(nil, &bought)
	if err != nil || more.Shares != number(t, "17.5") || *more.Cost != 185000 || more.Purchases[1].ID != "x" {
		t.Errorf("bought: %+v, %v", more, err)
	}
	changed := bought
	changed.Shares, changed.Cost = number(t, "1"), 2000
	if p2, err := more.Replace(&bought, &changed); err != nil || p2.Shares != number(t, "16") || *p2.Cost != 182000 {
		t.Errorf("changed: %+v, %v", p2, err)
	}
	if back, err := more.Replace(&bought, nil); err != nil || !same(back, p) {
		t.Errorf("removed: %+v, %v; want %+v", back, err, p)
	}
	one := read(t, domain.Holding{Shares: 1, Lots: []domain.Lot{{ID: "a", Date: day(2024, 1, 1), Shares: 1}}})
	if _, err := one.Replace(&one.Purchases[0], nil); !errors.Is(err, ErrNothing) {
		t.Errorf("removed the last shares: %v", err)
	}
	// While purchases and shares disagree, both change by the same.
	differs := read(t, domain.Holding{Shares: 3, CostBasisMinor: 900, Lots: []domain.Lot{{ID: "a", Date: day(2024, 1, 1), Shares: 4, CostBasisMinor: 700}, {ID: "b", Date: day(2024, 1, 2), Shares: 1, CostBasisMinor: 50}}})
	less, err := differs.Replace(&differs.Purchases[1], &Purchase{ID: "b", Day: day(2024, 1, 2), Shares: 2 * quantity.One, Cost: 70, Known: true})
	if err != nil || less.Shares != 4*quantity.One || *less.Cost != 920 || !less.Differ {
		t.Errorf("differs: %+v, %v", less, err)
	}
}

func TestWith(t *testing.T) {
	p := read(t, domain.Holding{Shares: 10, CostBasisMinor: 900, Lots: []domain.Lot{{ID: "a", Date: day(2024, 1, 10), Shares: 4, CostBasisMinor: 400}}})
	more, err := p.With(number(t, "12"), amount(1500))
	if err != nil || more.Undated.Shares != number(t, "8") || more.Undated.Cost != 1100 || *more.Cost != 1500 {
		t.Errorf("%+v, %v", more, err)
	}
	if unknown, err := p.With(number(t, "12"), nil); err != nil || unknown.Cost != nil || unknown.Undated.Known {
		t.Errorf("no cost: %+v, %v", unknown, err)
	}
	for _, c := range []struct {
		shares string
		cost   *int64
		want   error
	}{{"3.9", amount(900), ErrFewer}, {"0", nil, ErrNothing}, {"10", amount(399), ErrLess}, {"4", amount(401), ErrLess}} {
		if _, err := p.With(number(t, c.shares), c.cost); !errors.Is(err, c.want) {
			t.Errorf("%s shares: %v, want %v", c.shares, err, c.want)
		}
	}
	// A purchase whose cost nobody has said gets its part once the total is known.
	unknown := read(t, domain.Holding{Shares: 3, Lots: []domain.Lot{{ID: "a", Date: day(2024, 1, 1), Shares: 1, LotDetails: domain.LotDetails{CostUnknown: true}}}})
	if unknown.Cost != nil || unknown.Purchases[0].Known || unknown.Undated.Known {
		t.Errorf("unknown: %+v", unknown)
	}
	if known, err := unknown.With(3*quantity.One, amount(1000)); err != nil || known.Purchases[0].Cost != 333 || known.Undated.Cost != 667 || *known.Cost != 1000 {
		t.Errorf("now known: %+v, %v", known, err)
	}
}

// Whatever somebody does in whatever order: the parts add up to the holding, it is the same after it
// was stored, and money that went in comes out as cost of a sale or is still there (#364).
func FuzzHolding(f *testing.F) {
	f.Add(uint64(1), uint8(12))
	f.Add(uint64(99), uint8(40))
	f.Fuzz(func(t *testing.T, seed uint64, steps uint8) {
		random := rand.New(rand.NewPCG(seed, 7))
		orders := []Order{OldestFirst, DearestFirst, NewestFirst}
		h := domain.Holding{ID: "h", Shares: float64(1 + random.IntN(100)), CostBasisMinor: 1 + random.Int64N(1e6)}
		p := read(t, h)
		paid := *p.Cost
		var last *Sale
		var before Position
		for i := range steps {
			next, err := p, error(nil)
			switch action := random.IntN(5); {
			case action == 0 && last != nil && p.CanTakeBack(last.Used):
				if next, err = p.TakeBack(last.Used); err != nil || !same(next, before) {
					t.Fatalf("step %d: took back %+v, %v; want %+v", i, next, err, before)
				}
				paid += last.Cost
				last = nil
			case action <= 1 && p.Shares > 1:
				sale, err := p.Sell(1+quantity.Decimal(random.Int64N(int64(p.Shares)-1)), random.Int64N(1e6), day(2026, 1, 1), orders[random.IntN(3)])
				if err != nil {
					t.Fatalf("step %d: %v", i, err)
				}
				before, last, next = p, &sale, sale.Left
				paid -= sale.Cost
			case action == 2 && len(p.Purchases) > 0:
				old := p.Purchases[random.IntN(len(p.Purchases))]
				if next, err = p.Replace(&old, nil); errors.Is(err, ErrNothing) {
					continue
				}
				paid -= old.Cost
				last = nil
			default:
				bought := Purchase{ID: strconv.Itoa(int(i)), Day: day(2020+random.IntN(6), 1, 1), Shares: 1 + quantity.Decimal(random.Int64N(1e10)), Cost: random.Int64N(1e6), Known: true}
				next, err = p.Replace(nil, &bought)
				paid += bought.Cost
				last = nil
			}
			if err != nil {
				t.Fatalf("step %d: %v", i, err)
			}
			stored, err := next.Write(h)
			if err != nil {
				t.Fatalf("step %d: %v", i, err)
			}
			if p = read(t, stored); !same(p, next) {
				t.Fatalf("step %d: read %+v after writing %+v", i, p, next)
			}
			if p.Differ || p.Bought+p.Undated.Shares != p.Shares || *p.Cost != paid {
				t.Fatalf("step %d: %+v does not add up to %d", i, p, paid)
			}
		}
	})
}

// A version that only knows the older fields may change them. What it wrote then counts, and what this
// version writes can be read by the older one (#624).
func TestOlderVersions(t *testing.T) {
	new := domain.Holding{Shares: 2, CurrentPriceMinorPerShare: 1235, ExpenseRatioBps: 4, HoldingDetails: domain.HoldingDetails{
		Currency: "USD", Price: exact(t, "12.3456"), YearlyFee: exact(t, "0.035")}}
	if p := read(t, new); *p.Price != number(t, "12.3456") || *p.Fee != number(t, "0.035") {
		t.Errorf("the exact numbers are not used: %+v", p)
	}
	old := new
	old.CurrentPriceMinorPerShare, old.ExpenseRatioBps = 1300, 3
	if p := read(t, old); *p.Price != number(t, "13") || *p.Fee != number(t, "0.03") {
		t.Errorf("what an older version wrote is not used: %+v", p)
	}
	old.CurrentPriceMinorPerShare, old.ExpenseRatioBps = 0, 0
	if p := read(t, old); p.Price != nil || p.Fee != nil {
		t.Errorf("an older version removed them: %+v", p)
	}
	// Written again, the two agree, and an older version reads the nearest cent.
	old.CurrentPriceMinorPerShare = 1300
	stored, err := read(t, old).Write(old)
	if err != nil || *stored.Price != number(t, "13") || stored.CurrentPriceMinorPerShare != 1300 || stored.YearlyFee != nil {
		t.Errorf("%+v, %v", stored, err)
	}
	if stored, err = read(t, new).Write(new); err != nil || stored.CurrentPriceMinorPerShare != 1235 || stored.ExpenseRatioBps != 4 {
		t.Errorf("%+v, %v", stored, err)
	}
	// A price below half a cent is zero for the older version, and still known here.
	new.Price, new.CurrentPriceMinorPerShare = exact(t, "0.000023"), 0
	if p := read(t, new); p.Price == nil || *p.Price != number(t, "0.000023") {
		t.Errorf("a small price: %+v", p)
	}
	// An older version gives a purchase its cost and does not know the mark.
	bought := domain.Holding{Shares: 1, Lots: []domain.Lot{{ID: "a", Date: day(2024, 1, 1), Shares: 1, CostBasisMinor: 700, LotDetails: domain.LotDetails{CostUnknown: true}}}}
	if p := read(t, bought); p.Cost == nil || *p.Cost != 700 {
		t.Errorf("a cost an older version wrote: %+v", p)
	}
}

func FuzzOlderVersions(f *testing.F) {
	f.Add(int64(1_234_560_000), int64(1235))
	f.Add(int64(2300), int64(0))
	f.Fuzz(func(t *testing.T, units, cents int64) {
		units, cents = units&(1<<50-1), cents&(1<<40-1)
		fine := quantity.Decimal(units)
		h := domain.Holding{Shares: 1, HoldingDetails: domain.HoldingDetails{Currency: "USD", Price: &fine}}
		stored, err := Position{Currency: "USD", Shares: quantity.One, Price: &fine}.Write(h)
		if err != nil {
			t.Fatal(err)
		}
		if p := read(t, stored); p.Price == nil || *p.Price != fine {
			t.Fatalf("%v was written and read as %v", fine, p.Price)
		}
		written := stored.CurrentPriceMinorPerShare
		stored.CurrentPriceMinorPerShare = cents
		p := read(t, stored)
		switch {
		case cents == written:
			if *p.Price != fine {
				t.Fatalf("%v became %v though nobody changed it", fine, *p.Price)
			}
		case cents == 0:
			if p.Price != nil {
				t.Fatalf("a removed price is %v", *p.Price)
			}
		case *p.Price != quantity.Decimal(cents)*1_000_000:
			t.Fatalf("%d cents were read as %v", cents, *p.Price)
		}
	})
}

func TestCurrency(t *testing.T) {
	for _, c := range []struct {
		stored, entered, account, want string
		known                          bool
	}{
		{"", "", "USD", "USD", true}, {"", "", "EUR", "EUR", false}, {"USD", "", "EUR", "USD", true}, {"EUR", "", "EUR", "EUR", true},
		// The household counted in euros or yen when these were entered, whatever it counts in now.
		{"", "EUR", "USD", "USD", false}, {"", "JPY", "EUR", "EUR", false}, {"USD", "EUR", "USD", "USD", true},
	} {
		if got, known := Currency(c.stored, c.entered, c.account, "USD"); got != c.want || known != c.known {
			t.Errorf("%+v: %s, %v", c, got, known)
		}
	}
	p, err := Read(domain.Holding{Shares: 1, CurrentPriceMinorPerShare: 100, HoldingDetails: domain.HoldingDetails{Currency: "JPY"}}, "EUR", nil)
	if err != nil || p.Currency != "JPY" || *p.Price != 100*quantity.One {
		t.Errorf("%+v, %v", p, err)
	}
}
