// SPDX-License-Identifier: MIT

package holdings

import (
	"errors"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

func example(t testing.TB) Position {
	return read(t, domain.Holding{ID: "h", Shares: 15, CostBasisMinor: 180000, Lots: []domain.Lot{
		{ID: "old", Date: day(2024, 1, 10), Shares: 10, CostBasisMinor: 100000},
		{ID: "new", Date: day(2026, 11, 1), Shares: 5, CostBasisMinor: 80000},
	}})
}

// The expected results of docs/port/pages/investments.md.
func TestSell(t *testing.T) {
	for _, c := range []struct {
		order                         Order
		gain, long, short, left, cost int64
	}{
		{OldestFirst, 48000, 50000, -2000, 3, 48000},
		{DearestFirst, 30000, 35000, -5000, 3, 30000},
		{NewestFirst, 30000, 35000, -5000, 3, 30000},
	} {
		sale, err := example(t).Sell(number(t, "12"), 180000, day(2026, 12, 22), c.order)
		if err != nil {
			t.Fatal(err)
		}
		if sale.Gain != c.gain || sale.Long != c.long || sale.Short != c.short || sale.Undated != 0 ||
			sale.Left.Shares != quantity.Decimal(c.left)*quantity.One || *sale.Left.Cost != c.cost {
			t.Errorf("%s: %+v, cost left %d", c.order, sale, *sale.Left.Cost)
		}
	}
}

// Only what had been bought by the day of the sale can be sold (#624).
func TestSellBeforeBuying(t *testing.T) {
	p := example(t)
	if _, err := p.Sell(number(t, "12"), 100, day(2026, 10, 31), OldestFirst); !errors.Is(err, ErrTooMany) {
		t.Errorf("sold shares before they were bought: %v", err)
	}
	sale, err := p.Sell(number(t, "10"), 100, day(2026, 10, 31), NewestFirst)
	if err != nil || len(sale.Used) != 1 || sale.Used[0].ID != "old" {
		t.Errorf("sold %+v, %v; want the purchase of 2024", sale.Used, err)
	}
}

// Shares without a day can be sold; how long they were held stays unknown (#624).
func TestSellUndated(t *testing.T) {
	p := read(t, domain.Holding{Shares: 15, CostBasisMinor: 1500, Lots: []domain.Lot{{ID: "a", Date: day(2024, 1, 10), Shares: 5, CostBasisMinor: 700}}})
	sale, err := p.Sell(number(t, "12"), 2400, day(2026, 1, 10), OldestFirst)
	if err != nil || sale.Undated != 1200 || sale.Long != 120 || sale.Gain != 1320 {
		t.Errorf("%+v, %v", sale, err)
	}
	last, err := p.Sell(number(t, "5"), 1000, day(2026, 1, 10), NewestFirst)
	if err != nil || last.Long != 300 || last.Undated != 0 {
		t.Errorf("newest first: %+v, %v", last, err)
	}
}

func TestSellRefuses(t *testing.T) {
	one, today := quantity.One, day(2026, 12, 22)
	differs := read(t, domain.Holding{Shares: 1, Lots: []domain.Lot{{ID: "a", Shares: 2, Date: today}}})
	for name, c := range map[string]struct {
		position Position
		shares   quantity.Decimal
		received int64
		want     error
	}{
		"no shares":       {example(t), 0, 1, ErrNothing},
		"negative amount": {example(t), one, -1, ErrNothing},
		"too many":        {example(t), 16 * one, 1, ErrTooMany},
		"differs":         {differs, one, 1, ErrDiffer},
	} {
		if _, err := c.position.Sell(c.shares, c.received, today, OldestFirst); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := example(t).TakeBack([]Used{{}}); !errors.Is(err, ErrNothing) {
		t.Errorf("took back nothing: %v", err)
	}
}

func TestHeldLong(t *testing.T) {
	for _, c := range []struct {
		bought, sold time.Time
		want         bool
	}{
		{day(2024, 1, 10), day(2025, 1, 10), false},
		{day(2024, 1, 10), day(2025, 1, 11), true},
		{day(2023, 6, 15), day(2024, 6, 14), false}, // exact 365 days across leap year is still <= 1 calendar year
		{day(2023, 6, 15), day(2024, 6, 15), false}, // 366 days = exact 1 calendar year
		{day(2023, 6, 15), day(2024, 6, 16), true},  // 367 days > 1 calendar year
		{day(2024, 2, 29), day(2025, 2, 28), false},
		{day(2024, 2, 29), day(2025, 3, 1), true},
		{day(2023, 2, 28), day(2024, 2, 28), false},
		{day(2023, 2, 28), day(2024, 2, 29), false}, // the last day of February, by Revenue Ruling 66-7
		{day(2023, 2, 28), day(2024, 3, 1), true},
		{day(2024, 2, 28), day(2025, 2, 28), false},
		{day(2024, 2, 28), day(2025, 3, 1), true},
		{day(2023, 12, 31), day(2024, 12, 31), false},
		{day(2023, 12, 31), day(2025, 1, 1), true},
		{day(2025, 5, 15), day(2025, 5, 15), false},
		{day(2025, 5, 15), day(2024, 5, 15), false},
		{time.Time{}, day(2026, 1, 1), false},
		{day(2024, 1, 1), time.Time{}, false},
	} {
		if got := HeldLong(c.bought, c.sold); got != c.want {
			t.Errorf("bought %s, sold %s: %v, want %v", c.bought.Format(time.DateOnly), c.sold.Format(time.DateOnly), got, c.want)
		}
	}
}

// The holding-period dates and verdicts come from formal/lean/CashFlux/Tax.lean.
func TestHeldLongAsProved(t *testing.T) {
	for _, line := range lines(t, "holding-period.tsv") {
		bought := day(int(whole(t, line[0])), int(whole(t, line[1])), int(whole(t, line[2])))
		sold := day(int(whole(t, line[3])), int(whole(t, line[4])), int(whole(t, line[5])))
		want := whole(t, line[6]) == 1
		if got := HeldLong(bought, sold); got != want {
			t.Errorf("%v: HeldLong(%s, %s) = %v, want %v",
				line, bought.Format(time.DateOnly), sold.Format(time.DateOnly), got, want)
		}
	}
}

func lines(t *testing.T, name string) [][]string {
	t.Helper()
	raw, err := os.ReadFile("../../formal/lean/vectors/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for line := range strings.Lines(string(raw)) {
		out = append(out, strings.Split(strings.TrimRight(line, "\r\n"), "\t"))
	}
	if len(out) < 100 {
		t.Fatalf("%s has only %d lines", name, len(out))
	}
	return out
}

func whole(t *testing.T, text string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestValuesAsProved(t *testing.T) {
	for _, line := range lines(t, "share-values.tsv") {
		got, err := quantity.Value(quantity.Decimal(whole(t, line[0])), quantity.Decimal(whole(t, line[1])), int(whole(t, line[2])))
		if err != nil || got != whole(t, line[3]) {
			t.Errorf("%v: %d, %v", line, got, err)
		}
	}
}

// proved are lots as the proof writes them: term, shares and cost.
func proved(t *testing.T, text string) [][3]int64 {
	t.Helper()
	var out [][3]int64
	for _, lot := range strings.Split(text, ",") {
		f := strings.Split(lot, ":")
		out = append(out, [3]int64{whole(t, f[0]), whole(t, f[1]), whole(t, f[2])})
	}
	return out
}

func TestSalesAsProved(t *testing.T) {
	sold := day(2026, 6, 1)
	for _, line := range lines(t, "share-sales.tsv") {
		p, total := Position{Currency: "USD"}, int64(0)
		for i, lot := range proved(t, line[0]) {
			total += lot[2]
			p.Shares += quantity.Decimal(lot[1])
			purchase := Purchase{Shares: quantity.Decimal(lot[1]), Cost: lot[2], Known: true}
			if lot[0] == 0 {
				p.Undated = purchase
				continue
			}
			purchase.ID, purchase.Day = strconv.Itoa(i), day(2020, 1, 1+i)
			if lot[0] == 2 {
				purchase.Day = day(2026, 1, 1+i)
			}
			p.Bought += purchase.Shares
			p.Purchases = append(p.Purchases, purchase)
		}
		p.Cost = &total
		sale, err := p.Sell(quantity.Decimal(whole(t, line[1])), whole(t, line[2]), sold, OldestFirst)
		if err != nil {
			t.Fatalf("%v: %v", line, err)
		}
		var used [][4]int64
		proceeds := strings.Split(line[5], ",")
		for i, lot := range proved(t, line[3]) {
			if lot[1] > 0 {
				used = append(used, [4]int64{lot[0], lot[1], lot[2], whole(t, proceeds[i])})
			}
		}
		var got [][4]int64
		for _, u := range sale.Used {
			got = append(got, [4]int64{map[Term]int64{Undated: 0, Long: 1, Short: 2}[u.Term], int64(u.Shares), u.Cost, u.Proceeds})
		}
		if !slices.Equal(got, used) || sale.Undated != whole(t, line[6]) || sale.Long != whole(t, line[7]) || sale.Short != whole(t, line[8]) {
			t.Errorf("%v: %+v", line, sale)
		}
		if back, err := sale.back(); err != nil || !reflect.DeepEqual(back, p) {
			t.Errorf("%v: took back %+v, %v; want %+v", line, back, err, p)
		}
	}
}

// back takes a sale back after it was stored and read again.
func (s Sale) back() (Position, error) {
	used := UsedIn(domain.RealizedSale{SaleDetails: domain.SaleDetails{Used: s.Lots()}})
	if !s.Left.CanTakeBack(used) {
		return Position{}, errors.New("it cannot be taken back")
	}
	return s.Left.TakeBack(used)
}

// Shares whose cost nobody has said can be sold. The gain is unknown, not all of the proceeds (#628).
func TestSellUnknownCost(t *testing.T) {
	p := read(t, domain.Holding{Shares: 15, Lots: []domain.Lot{{ID: "a", Date: day(2024, 1, 10), Shares: 5, CostBasisMinor: 700}}})
	first, err := p.Sell(number(t, "10"), 2400, day(2026, 1, 10), OldestFirst)
	if err != nil || first.Known || first.Left.Cost == nil || *first.Left.Cost != 700 {
		t.Errorf("%+v, %v; the cost of what is left is known", first, err)
	}
	if back, err := first.back(); err != nil || !reflect.DeepEqual(back, p) {
		t.Errorf("took back %+v, %v", back, err)
	}
	dear, err := p.Sell(number(t, "5"), 1000, day(2026, 1, 10), DearestFirst)
	if err != nil || !dear.Known || dear.Gain != 300 || dear.Left.Cost != nil {
		t.Errorf("dearest first: %+v, %v", dear, err)
	}
}

// A purchase that was sold as a whole comes back as it was: without a cost when nobody has said it.
func TestTakeBackKeepsACostUnknown(t *testing.T) {
	p := read(t, domain.Holding{Shares: 20, Lots: []domain.Lot{
		{ID: "a", Date: day(2025, 1, 2), Shares: 10, CostUnknown: true},
		{ID: "b", Date: day(2026, 2, 1), Shares: 10, CostBasisMinor: 1000},
	}})
	for _, shares := range []string{"4", "10", "15", "20"} {
		sale, err := p.Sell(number(t, shares), 2400, day(2026, 12, 1), OldestFirst)
		if err != nil {
			t.Fatal(err)
		}
		if back, err := sale.back(); err != nil || !reflect.DeepEqual(back, p) {
			t.Errorf("%s sold: took back %+v, %v; want %+v", shares, back, err, p)
		}
	}
}

// A sale cannot be taken back once something else has changed what it used.
func TestCanTakeBack(t *testing.T) {
	sold := day(2026, 12, 22)
	first, err := example(t).Sell(number(t, "2"), 1000, sold, OldestFirst)
	if err != nil {
		t.Fatal(err)
	}
	same, _ := first.Left.Sell(number(t, "1"), 1000, sold, OldestFirst)
	other, _ := first.Left.Sell(number(t, "1"), 1000, sold, NewestFirst)
	if !first.Left.CanTakeBack(first.Used) || same.Left.CanTakeBack(first.Used) || !other.Left.CanTakeBack(first.Used) {
		t.Error("a later sale counts only when it used the same purchase")
	}
	moved := first.Left
	moved.Purchases = slices.Clone(moved.Purchases)
	moved.Purchases[0].Day = day(2024, 1, 11)
	dearer := first.Left
	dearer.Purchases = slices.Clone(dearer.Purchases)
	dearer.Purchases[0].Cost++
	if moved.CanTakeBack(first.Used) || dearer.CanTakeBack(first.Used) || first.Left.CanTakeBack(nil) {
		t.Error("a purchase that was changed does not count, nor a sale without purchases")
	}
}

// Selling in any order, writing and reading in between, never loses a share or a cent, and taking the
// sales back from the last to the first ends where it began.
func TestSalesInARow(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	orders := []Order{OldestFirst, DearestFirst, NewestFirst}
	for round := range 400 {
		h := domain.Holding{ID: "h"}
		for i := range random.IntN(5) {
			shares := float64(1+random.IntN(1e6)) / 1000
			h.Lots = append(h.Lots, domain.Lot{ID: strconv.Itoa(i), Date: day(2020+random.IntN(6), 1, 1), Shares: shares, CostBasisMinor: random.Int64N(1e7)})
			if random.IntN(8) == 0 {
				h.Lots[i].CostUnknown, h.Lots[i].CostBasisMinor = true, 0
			}
			h.CostBasisMinor += h.Lots[i].CostBasisMinor
		}
		var err error
		if h.Shares, err = read(t, domain.Holding{Shares: 1000 * float64(1+random.IntN(9)), Lots: h.Lots}).Shares.Float(); err != nil {
			t.Fatal(err)
		}
		h.CostBasisMinor += random.Int64N(1e6)
		p := read(t, h)
		if p.Differ {
			continue
		}
		states, sales := []Position{p}, []Sale{}
		cost, gain, received := int64(0), int64(0), int64(0)
		for p.Shares > 0 {
			shares := min(p.Shares, quantity.Decimal(1+random.Int64N(int64(p.Shares)/3+1e8)))
			got := random.Int64N(1e6)
			sale, err := p.Sell(shares, got, day(2026, 1, 1), orders[random.IntN(3)])
			if err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
			stored, err := sale.Left.Write(h)
			if err != nil {
				t.Fatal(err)
			}
			if p = read(t, stored); p.Shares > 0 && !reflect.DeepEqual(p, sale.Left) {
				t.Fatalf("round %d: read %+v after writing %+v", round, p, sale.Left)
			}
			cost, gain, received = cost+sale.Cost, gain+sale.Gain, received+got
			states, sales = append(states, sale.Left), append(sales, sale)
		}
		if whole := states[0].Cost; whole != nil && (cost != *whole || gain != received-cost) {
			t.Fatalf("round %d: cost %d of %d, gain %d of %d", round, cost, *whole, gain, received-cost)
		}
		for i, sale := range slices.Backward(sales) {
			back, err := sale.back()
			if err != nil || !reflect.DeepEqual(back, states[i]) {
				t.Fatalf("round %d: took back %+v, %v; want %+v", round, back, err, states[i])
			}
		}
	}
}
