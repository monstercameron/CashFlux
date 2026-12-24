// SPDX-License-Identifier: MIT

package resilience

import (
	"errors"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func rate(t *testing.T, hundredths int64) money.Rate {
	t.Helper()
	r, err := money.NewRate(hundredths, 10000)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The figures come from the Lean model.
func TestShocksMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/shocks.tsv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		f := strings.Split(line, "\t")
		n := make([]int64, len(f))
		for i := range f {
			if n[i], err = strconv.ParseInt(f[i], 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		p := Position{Cash: n[0], Income: n[1], Cost: n[2], Cards: []Card{{n[5], rate(t, n[6]), true}, {n[7], rate(t, n[8]), true}}}
		cut, err := CutIncome(p, int(n[3]))
		if err != nil || cut.Spare != n[10] || cut.Spare < 0 && cut.Tenths != n[11] {
			t.Fatalf("%s: cut %+v, %v", line, cut, err)
		}
		bill, err := PayBill(p, n[4])
		if err != nil || bill.Left != n[12] || bill.Debt != n[13] || bill.Known != (n[14] >= 0) || bill.Known && bill.Interest != n[14] {
			t.Fatalf("%s: bill %+v, %v", line, bill, err)
		}
		dearer, err := RaiseRates(p, int(n[9]))
		if err != nil || dearer != (Dearer{n[15], n[16]}) {
			t.Fatalf("%s: rates %+v, %v", line, dearer, err)
		}
	}
}

// $12,000 of cash, $2,500 of spending and a mortgage payment of $1,500 last three months, not four.
func TestLoanPaymentsHaveToBePaidWithoutIncome(t *testing.T) {
	cut, err := CutIncome(Position{Cash: 1200000, Income: 500000, Cost: 250000 + 150000}, 100)
	if err != nil || cut != (Cut{Spare: -400000, Tenths: 30}) {
		t.Errorf("%+v, %v", cut, err)
	}
}

// Five points more on $100 are $5.00 a year. Twelve rounded months would be $5.04.
func TestAYearOfInterestIsNotTwelveRoundedMonths(t *testing.T) {
	got, err := RaiseRates(Position{Cards: []Card{{Owed: 10000}}}, 5)
	if err != nil || got != (Dearer{Monthly: 42, Yearly: 500}) {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestInterestIsUnknownWithoutARate(t *testing.T) {
	for name, cards := range map[string][]Card{
		"no cards": nil,
		"no rates": {{Owed: 100}, {Owed: 1}},
	} {
		got, err := PayBill(Position{Cash: 100, Cards: cards}, 300)
		if err != nil || got != (Bill{Debt: 200}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for name, cards := range map[string][]Card{
		"one card has no rate":          {{Owed: 100, Yearly: rate(t, 2400), Known: true}, {Owed: 900}},
		"nothing is owed on the card":   {{Yearly: rate(t, 2400), Known: true}},
		"nothing is owed on both cards": {{Yearly: rate(t, 1200), Known: true}, {Yearly: rate(t, 3600), Known: true}},
	} {
		got, err := PayBill(Position{Cards: cards}, 10000)
		if err != nil || got != (Bill{Debt: 10000, Interest: 200, Known: true}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestWhatCannotBeWorkedOutIsRefused(t *testing.T) {
	ok := Position{Cash: 1, Income: 1, Cost: 1}
	calls := map[string]func() error{
		"cut below nothing":    func() error { _, err := CutIncome(ok, -1); return err },
		"cut above everything": func() error { _, err := CutIncome(ok, 101); return err },
		"cash below nothing":   func() error { _, err := CutIncome(Position{Cash: -1}, 10); return err },
		"bill below nothing":   func() error { _, err := PayBill(ok, -1); return err },
		"points below nothing": func() error { _, err := RaiseRates(ok, -1); return err },
		"an overpaid card":     func() error { _, err := RaiseRates(Position{Cards: []Card{{Owed: -1}}}, 5); return err },
		"an overpaid card, bill": func() error {
			_, err := PayBill(Position{Cards: []Card{{Owed: -1}}}, 5)
			return err
		},
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	huge := Position{Cash: math.MaxInt64, Income: 1, Cost: 1, Cards: []Card{{Owed: math.MaxInt64}, {Owed: 1}}}
	if _, err := RaiseRates(huge, 5); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("owed: %v", err)
	}
	if _, err := RaiseRates(Position{Cards: []Card{{Owed: math.MaxInt64}}}, 2000); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("interest: %v", err)
	}
	if _, err := CutIncome(Position{Cash: math.MaxInt64, Cost: 1}, 100); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("months: %v", err)
	}
}

func TestBillsAreRoundAndFitTheHousehold(t *testing.T) {
	for month, want := range map[int64][]int64{
		352000: {100000, 200000, 400000, 700000}, // the example of the design
		0:      nil,
		-5:     nil,
		1:      {1, 2},
		100:    {30, 50, 100, 200},
	} {
		got, err := BillSizes(month)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("BillSizes(%d) = %v, %v, want %v", month, got, err, want)
		}
	}
	for month := int64(1000); month < 1000000; month += 37 {
		got, err := BillSizes(month)
		if err != nil || len(got) != 4 || !slices.IsSorted(got) || got[StandardSize]*3 < month || got[StandardSize]*3 > month*2 {
			t.Fatalf("BillSizes(%d) = %v, %v", month, got, err)
		}
	}
	if got, err := BillSizes(math.MaxInt64 / 2); err != nil || got[len(got)-1] <= 0 {
		t.Errorf("the largest amounts: %v, %v", got, err)
	}
	if _, err := BillSizes(math.MaxInt64); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("twice the largest amount: %v", err)
	}
}
