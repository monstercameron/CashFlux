// SPDX-License-Identifier: MIT

package capgains

import (
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestLossLimit(t *testing.T) {
	for _, c := range []struct {
		currency string
		separate bool
		want     int64
		ok       bool
	}{{"USD", false, 300_000, true}, {"USD", true, 150_000, true}, {"EUR", false, 0, false}, {"EUR", true, 0, false}} {
		if got, ok := LossLimit(c.currency, c.separate); got != c.want || ok != c.ok {
			t.Errorf("%s, separate %v: %d, %v; want %d, %v", c.currency, c.separate, got, ok, c.want, c.ok)
		}
	}
}

func TestSettle(t *testing.T) {
	for _, c := range []struct {
		name        string
		short, long int64
		before      Carried
		want        Loss
	}{
		{"a gain says nothing", 0, 400_000, Carried{}, Loss{}},
		{"neither", 250_000, -250_000, Carried{}, Loss{}},
		{"a small loss counts at once", -50_000, 0, Carried{}, Loss{Now: 50_000}},
		{"a cent less than the limit", 100_000, -399_999, Carried{}, Loss{Now: 299_999}},
		{"the limit", 100_000, -400_000, Carried{}, Loss{Now: 300_000}},
		{"a cent more", 100_000, -400_001, Carried{}, Loss{Now: 300_000, Later: Carried{Long: 1}}},
		{"the short part goes first", -200_000, -500_000, Carried{}, Loss{Now: 300_000, Later: Carried{Long: 400_000}}},
		{"a long gain lowers the short loss", -500_000, 100_000, Carried{}, Loss{Now: 300_000, Later: Carried{Short: 100_000}}},
		{"what came over counts first against a gain", 400_000, 0, Carried{Short: 100_000, Long: 200_000}, Loss{}},
		{"a year without sales uses up its part", 0, 0, Carried{Short: 100_000, Long: 900_000}, Loss{Now: 300_000, Later: Carried{Long: 700_000}}},
	} {
		got, err := Summary{ShortTermMinor: c.short, LongTermMinor: c.long}.Settle(c.before, 300_000)
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
}

func TestSettleRefusesWhatDoesNotFit(t *testing.T) {
	for _, c := range []struct {
		short, long int64
		before      Carried
	}{
		{math.MinInt64, -1, Carried{}},
		{math.MinInt64, 0, Carried{Short: 1}},
		{0, math.MinInt64, Carried{Long: 1}},
		{math.MaxInt64, math.MinInt64, Carried{}},
	} {
		if got, err := (Summary{ShortTermMinor: c.short, LongTermMinor: c.long}).Settle(c.before, 300_000); !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%+v: %+v, %v", c, got, err)
		}
	}
}

// vectors reads a file of whole numbers that formal/lean/generate/Tax.lean wrote.
func vectors(t *testing.T, name string, fields int) [][]int64 {
	t.Helper()
	raw, err := os.ReadFile("../../formal/lean/vectors/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]int64
	for line := range strings.Lines(string(raw)) {
		var row []int64
		for _, text := range strings.Split(strings.TrimRight(line, "\r\n"), "\t") {
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			row = append(row, n)
		}
		if len(row) != fields {
			t.Fatalf("%s: %d fields in %q, want %d", name, len(row), line, fields)
		}
		out = append(out, row)
	}
	if len(out) < 400 {
		t.Fatalf("%s has only %d lines", name, len(out))
	}
	return out
}

func TestLossCapAsProved(t *testing.T) {
	for _, row := range vectors(t, "loss-cap.tsv", 6) {
		code := "EUR"
		if row[1] == 1 {
			code = "USD"
		}
		limit, ok := LossLimit(code, row[2] == 1)
		if !ok {
			if row[3] != 0 {
				t.Errorf("%v: there is no limit in %s", row, code)
			}
			continue
		}
		loss, err := Summary{ShortTermMinor: row[0]}.Settle(Carried{}, limit)
		if err != nil || (loss.Now > 0) != (row[3] == 1) || loss.Now != row[4] || loss.Later != (Carried{Short: row[5]}) {
			t.Errorf("%v: %+v, %v", row, loss, err)
		}
	}
}

// Three years after another, each with what the one before left over.
func TestLossYearsAsProved(t *testing.T) {
	for _, row := range vectors(t, "loss-years.tsv", 20) {
		before := Carried{Short: row[0], Long: row[1]}
		for year := range 3 {
			of := row[2+6*year:]
			limit, _ := LossLimit("USD", of[2] == 1)
			loss, err := Summary{ShortTermMinor: of[0], LongTermMinor: of[1]}.Settle(before, limit)
			if want := (Loss{Now: of[3], Later: Carried{Short: of[4], Long: of[5]}}); err != nil || loss != want {
				t.Fatalf("%v, year %d: %+v, %v; want %+v", row, year+1, loss, err, want)
			}
			before = loss.Later
		}
	}
}

func TestCarriedInto(t *testing.T) {
	joint := func(int) (int64, error) { return 300_000, nil }
	free, francs := sale("free", d(2024, time.May, 1), 0, 0, 0, 0, "fifo"), sale("francs", d(2025, time.May, 1), -1, 0, 0, 0, "fifo")
	free.CostUnknown, francs.Currency = true, "CHF"
	sales := []domain.RealizedSale{
		sale("a", d(2022, time.March, 1), -1_000_000, -200_000, 0, 0, "fifo"),
		free, francs,
		sale("this year", d(2026, time.January, 1), -5_000_000, 0, 0, 0, "fifo"),
	}
	for year, want := range map[int]Before{
		2021: {}, 2022: {},
		2023: {Carried: Carried{Short: 700_000, Long: 200_000}},
		2024: {Carried: Carried{Short: 400_000, Long: 200_000}}, // nothing was sold in 2023
		2025: {Carried: Carried{Short: 100_000, Long: 200_000}, Unknown: 1},
		2026: {Unknown: 1, Missing: []string{"CHF"}},
	} {
		got, err := CarriedInto(year, sales, books(), joint)
		if err != nil || got.Carried != want.Carried || got.Unknown != want.Unknown || !slices.Equal(got.Missing, want.Missing) {
			t.Errorf("into %d: %+v, %v; want %+v", year, got, err, want)
		}
	}
	separate := func(year int) (int64, error) {
		limit, _ := LossLimit("USD", year == 2023)
		return limit, nil
	}
	if got, err := CarriedInto(2024, sales, books(), separate); err != nil || got.Carried != (Carried{Short: 550_000, Long: 200_000}) {
		t.Errorf("with a separate return in 2023: %+v, %v", got, err)
	}
	if _, err := CarriedInto(2024, sales, books(), func(int) (int64, error) { return 0, os.ErrInvalid }); err == nil {
		t.Error("the limit of a year is not known, and nobody hears of it")
	}
}

// Over any years, what was lost less what was gained is what was deducted and what is left, unless a
// gain was larger than the losses before it.
func TestRandomYearsKeepEveryCent(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 4))
	for round := range 300 {
		var sales []domain.RealizedSale
		for i := range 1 + random.IntN(8) {
			sales = append(sales, sale(strconv.Itoa(i), d(2015+random.IntN(10), time.Month(1+random.IntN(12)), 1+random.IntN(28)),
				random.Int64N(1_500_000)-1_000_000, random.Int64N(1_500_000)-1_000_000, 0, 0, "fifo"))
		}
		left := Carried{}
		for year := 2015; year <= 2026; year++ {
			got, err := CarriedInto(year, sales, books(), func(int) (int64, error) { return 300_000, nil })
			if err != nil || got.Carried != left {
				t.Fatalf("round %d: %+v, %v comes over into %d; want %+v", round, got, err, year, left)
			}
			net := -left.Short - left.Long
			for _, one := range sales {
				if one.Date.Year() == year {
					net += one.GainMinor
				}
			}
			loss, err := gather(t, sales, d(year, time.January, 1), d(year+1, time.January, 1)).Settle(left, 300_000)
			if err != nil || loss.Now+loss.Later.Short+loss.Later.Long != max(0, -net) || loss.Now > 300_000 {
				t.Fatalf("round %d, %d: %+v, %v of a net of %d", round, year, loss, err, net)
			}
			left = loss.Later
		}
	}
}
