// SPDX-License-Identifier: MIT

package holdings

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

func day(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

func number(t testing.TB, text string) quantity.Decimal {
	t.Helper()
	d, err := quantity.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func exact(t testing.TB, text string) *quantity.Decimal {
	d := number(t, text)
	return &d
}

func read(t testing.TB, h domain.Holding) Position {
	t.Helper()
	p, err := Read(h, "USD", nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The sample household of docs/port/pages/investments.md.
func TestValueAndGain(t *testing.T) {
	for _, c := range []struct {
		shares                   float64
		price, cost, value, gain int64
	}{
		{412.6, 4120, 1310000, 1699912, 389912},
		{19.6, 29350, 442000, 575260, 133260},
		{2, 132000, 120000, 264000, 144000},
		{6, 25150, 180000, 150900, -29100},
		{15, 2770, 64000, 41550, -22450},
		{12, 6790, 50000, 81480, 31480},
		{0.145, 100, 10, 15, 5}, // #626: used to be 14
	} {
		p := read(t, domain.Holding{Shares: c.shares, CurrentPriceMinorPerShare: c.price, CostBasisMinor: c.cost})
		value, ok, err := p.Value()
		if err != nil || !ok || value.Amount != c.value || value.Currency != "USD" {
			t.Errorf("%v at %d is worth %v, %v, %v; want %d", c.shares, c.price, value, ok, err, c.value)
		}
		gain, ok, err := p.Gain()
		if err != nil || !ok || gain.Amount != c.gain {
			t.Errorf("%v at %d gained %v, %v, %v; want %d", c.shares, c.price, gain, ok, err, c.gain)
		}
	}
}

// A price below a cent used to become zero (#626).
func TestSmallPrice(t *testing.T) {
	p := read(t, domain.Holding{Shares: 1_000_000, HoldingDetails: domain.HoldingDetails{Price: exact(t, "0.00001234")}})
	if value, ok, err := p.Value(); err != nil || !ok || value.Amount != 1234 {
		t.Errorf("worth %v, %v, %v; want 12.34", value, ok, err)
	}
}

// Unknown is not zero (#628).
func TestUnknown(t *testing.T) {
	noPrice := read(t, domain.Holding{Shares: 3, CostBasisMinor: 500})
	if _, ok, err := noPrice.Value(); ok || err != nil {
		t.Errorf("a holding without a price has a value (%v)", err)
	}
	if _, ok, _ := noPrice.Gain(); ok {
		t.Error("a holding without a price has a gain")
	}
	noCost := read(t, domain.Holding{Shares: 3, CurrentPriceMinorPerShare: 500})
	if _, ok, _ := noCost.Gain(); ok {
		t.Error("a holding without a cost has a gain")
	}
	free := read(t, domain.Holding{Shares: 3, CurrentPriceMinorPerShare: 500, HoldingDetails: domain.HoldingDetails{CostKnown: true}})
	if gain, ok, _ := free.Gain(); !ok || gain.Amount != 1500 {
		t.Errorf("free shares gained %v, %v; want 15.00", gain, ok)
	}
	if _, ok, _ := free.FeeByYear(); ok {
		t.Error("a fund without a fee entered has one")
	}
}

func TestFeeByYear(t *testing.T) {
	h := domain.Holding{Shares: 100, CurrentPriceMinorPerShare: 10000, ExpenseRatioBps: 75}
	if fee, ok, err := read(t, h).FeeByYear(); err != nil || !ok || fee.Amount != 7500 {
		t.Errorf("0.75%% of 10,000.00 is %v, %v, %v", fee, ok, err)
	}
	h.YearlyFee, h.ExpenseRatioBps = exact(t, "0.015"), 2 // finer than a hundredth of a percent
	if fee, ok, err := read(t, h).FeeByYear(); err != nil || !ok || fee.Amount != 150 {
		t.Errorf("0.015%% of 10,000.00 is %v, %v, %v", fee, ok, err)
	}
}

func TestRest(t *testing.T) {
	lot := domain.Lot{ID: "a", Date: day(2024, 1, 10), Shares: 4, CostBasisMinor: 400}
	for name, c := range map[string]struct {
		holding domain.Holding
		undated Purchase
		cost    int64
		known   bool
		differ  bool
	}{
		"no purchases":      {domain.Holding{Shares: 10, CostBasisMinor: 900}, Purchase{Shares: number(t, "10"), Cost: 900, Known: true}, 900, true, false},
		"some purchases":    {domain.Holding{Shares: 10, CostBasisMinor: 900, Lots: []domain.Lot{lot}}, Purchase{Shares: number(t, "6"), Cost: 500, Known: true}, 900, true, false},
		"all purchases":     {domain.Holding{Shares: 4, CostBasisMinor: 900, Lots: []domain.Lot{lot}}, Purchase{}, 400, true, false},
		"cost unknown":      {domain.Holding{Shares: 10, Lots: []domain.Lot{lot}}, Purchase{Shares: number(t, "6")}, 0, false, false},
		"too many shares":   {domain.Holding{Shares: 3, CostBasisMinor: 900, Lots: []domain.Lot{lot}}, Purchase{}, 900, true, true},
		"purchases cost it": {domain.Holding{Shares: 10, CostBasisMinor: 300, Lots: []domain.Lot{lot}}, Purchase{Shares: number(t, "6"), Cost: -100, Known: true}, 300, true, true},
	} {
		p := read(t, c.holding)
		if p.Undated != c.undated || p.Differ != c.differ || (p.Cost != nil) != c.known || (c.known && *p.Cost != c.cost) {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

// What is written and read again is the same position.
func TestWrite(t *testing.T) {
	h := domain.Holding{ID: "h", Name: "Fund", Shares: 10.12345678, CostBasisMinor: 900, CurrentPriceMinorPerShare: 13, ExpenseRatioBps: 8, Lots: []domain.Lot{
		{ID: "b", Date: day(2025, 1, 10), Shares: 1.5, CostBasisMinor: 100, Note: "second"},
		{ID: "a", Date: day(2024, 1, 10), Shares: 4, CostBasisMinor: 400},
	}, HoldingDetails: domain.HoldingDetails{Price: exact(t, "0.125"), YearlyFee: exact(t, "0.075")}}
	p := read(t, h)
	out, err := p.Write(h)
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != "Fund" || out.CurrentPriceMinorPerShare != 13 || out.ExpenseRatioBps != 8 || !out.CostKnown || out.Currency != "USD" {
		t.Errorf("wrote %+v", out)
	}
	if again := read(t, out); !reflect.DeepEqual(again, p) {
		t.Errorf("read %+v after writing %+v", again, p)
	}
}

func TestReadRefuses(t *testing.T) {
	huge := 1e300
	for name, h := range map[string]domain.Holding{
		"shares":   {Shares: huge},
		"purchase": {Shares: 1, Lots: []domain.Lot{{ID: "a", Shares: huge}}},
		"sum":      {Shares: 1, Lots: []domain.Lot{{ID: "a", Shares: 9e10}, {ID: "b", Shares: 9e10}}},
		"cost":     {Shares: 1, Lots: []domain.Lot{{ID: "a", Shares: 1, CostBasisMinor: 1 << 62}, {ID: "b", Shares: 1, CostBasisMinor: 1 << 62}}},
		"price":    {Shares: 1, CurrentPriceMinorPerShare: 1 << 62},
	} {
		if _, err := Read(h, "USD", nil); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	p := Position{Currency: "USD", Shares: 1<<63 - 1}
	if _, err := p.Write(domain.Holding{}); !errors.Is(err, quantity.ErrRange) {
		t.Errorf("a number that cannot be stored exactly was written: %v", err)
	}
}

// What a fund takes depends on its price, unless it takes nothing.
func TestFeeByYearWithoutAPrice(t *testing.T) {
	h := domain.Holding{Shares: 100, ExpenseRatioBps: 75}
	if fee, ok, err := read(t, h).FeeByYear(); err != nil || ok {
		t.Errorf("without a price it takes %v, %v, %v", fee, ok, err)
	}
	h.YearlyFee, h.ExpenseRatioBps = exact(t, "0"), 0
	if fee, ok, err := read(t, h).FeeByYear(); err != nil || !ok || !fee.IsZero() {
		t.Errorf("a fee of zero is %v, %v, %v", fee, ok, err)
	}
}
