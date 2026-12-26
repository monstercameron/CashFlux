// SPDX-License-Identifier: MIT

package inflation_test

import (
	"errors"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/inflation"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The figures come from formal/lean/generate/Inflation.lean, whose definitions are proved in
// formal/lean/CashFlux/Inflation.lean.
func TestInflationMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "inflation.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), "\n")
	if len(lines) < 1000 {
		t.Fatalf("only %d vector lines, want at least 1000", len(lines))
	}
	for i, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) != 4 {
			t.Fatalf("line %d: got %d fields, want 4", i+1, len(fields))
		}
		vals := make([]int64, 4)
		for j, f := range fields {
			v, err := strconv.ParseInt(f, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", i+1, j, err)
			}
			vals[j] = v
		}
		amount, bps, months, want := vals[0], vals[1], int(vals[2]), vals[3]
		pct := float64(bps) / 100 // float: a percentage with two decimals

		got, err := inflation.InToday(amount, pct, months)
		if err != nil || got != want {
			t.Fatalf("line %d: InToday(%d, %v%%, %d) = %d, %v; want %d", i+1, amount, pct, months, got, err, want)
		}

		// Sign symmetry proved in CashFlux.Inflation.inTodayMonths_neg.
		if amount != math.MinInt64 {
			negGot, err := inflation.InToday(-amount, pct, months)
			if err != nil || negGot != -want {
				t.Fatalf("line %d: InToday(%d, %v%%, %d) = %d, %v; want %d", i+1, -amount, pct, months, negGot, err, -want)
			}
		}

		// RealMinor agrees with InToday when given exact years = months / 12.
		gotReal, ok := inflation.RealMinor(amount, pct, float64(months)/12)
		if !ok || gotReal != want {
			t.Fatalf("line %d: RealMinor(%d, %v%%, %d/12) = %d, %v; want %d, true", i+1, amount, pct, months, gotReal, ok, want)
		}
	}
}

// Under steep deflation over a sub-year horizon, taking the 12th root of the small yearly factor
// (< 1) truncated away significant digits and could underflow to zero (producing ErrDivisionByZero).
// Inverting first keeps the radicand > 1 so all 30 fractional digits are preserved and overflow
// reports money.ErrOverflow.
func TestSubYearDeflationPrecisionAndOverflow(t *testing.T) {
	// Verify exact rounding against (2*got - 1)^12 <= (2*amount)^12 * (den/num)^months <= (2*got + 1)^12.
	for _, tc := range []struct {
		amount   int64
		ratePct  float64
		num, den int64
		months   int
		want     int64
	}{
		{amount: 7000, ratePct: -50, num: 1, den: 2, months: 601, want: 8349945794696300893},
		{amount: 7, ratePct: -90, num: 1, den: 10, months: 217, want: 8480693610400119125},
	} {
		got, err := inflation.InToday(tc.amount, tc.ratePct, tc.months)
		if err != nil {
			t.Fatalf("InToday(%d, %v, %d) unexpected error: %v", tc.amount, tc.ratePct, tc.months, err)
		}
		if got != tc.want {
			t.Fatalf("InToday(%d, %v, %d) = %d, want %d", tc.amount, tc.ratePct, tc.months, got, tc.want)
		}
		// Independent exact check via 12th powers (using big.Int so 2*got never overflows int64):
		// (2*got - 1)^12 * num^months <= (2*amount)^12 * den^months <= (2*got + 1)^12 * num^months
		twoGot := new(big.Int).Lsh(big.NewInt(got), 1)
		lo := new(big.Int).Exp(new(big.Int).Sub(twoGot, big.NewInt(1)), big.NewInt(12), nil)
		hi := new(big.Int).Exp(new(big.Int).Add(twoGot, big.NewInt(1)), big.NewInt(12), nil)
		mid := new(big.Int).Exp(new(big.Int).Lsh(big.NewInt(tc.amount), 1), big.NewInt(12), nil)
		numPow := new(big.Int).Exp(big.NewInt(tc.num), big.NewInt(int64(tc.months)), nil)
		denPow := new(big.Int).Exp(big.NewInt(tc.den), big.NewInt(int64(tc.months)), nil)
		lo.Mul(lo, numPow)
		hi.Mul(hi, numPow)
		mid.Mul(mid, denPow)
		if lo.Cmp(mid) > 0 || mid.Cmp(hi) > 0 {
			t.Fatalf("InToday(%d, %v, %d) = %d is more than 0.5 minor units from exact value",
				tc.amount, tc.ratePct, tc.months, got)
		}
	}

	// Steep deflation overflowing int64 must report money.ErrOverflow, never money.ErrDivisionByZero.
	for _, months := range []int{360, 361, 1201, 2399} {
		_, err := inflation.InToday(100, -90, months)
		if !errors.Is(err, money.ErrOverflow) {
			t.Fatalf("InToday(100, -90, %d) err = %v, want errors.Is(_, money.ErrOverflow)", months, err)
		}
		if errors.Is(err, money.ErrDivisionByZero) {
			t.Fatalf("InToday(100, -90, %d) returned ErrDivisionByZero: %v", months, err)
		}
	}
}

// RealMinor must reject any negative years (even small fractions that would round to -0.0 months)
// and any years exceeding MaxYears (even fractions that would round back down to MaxYears*12).
func TestRealMinorRejectsOutOfRangeYears(t *testing.T) {
	for _, years := range []float64{-0.001, -0.01, -0.04, -1, 200.01, 200.04, 201, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got, ok := inflation.RealMinor(10000, 3, years); ok {
			t.Errorf("RealMinor(10000, 3, %v) = %d, true; want false", years, got)
		}
	}
	// Exact endpoints 0 and MaxYears are accepted.
	if got, ok := inflation.RealMinor(10000, 3, 0); !ok || got != 10000 {
		t.Errorf("RealMinor(10000, 3, 0) = %d, %v; want 10000, true", got, ok)
	}
	wantMax, err := inflation.InToday(100000000, 3, inflation.MaxYears*12)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := inflation.RealMinor(100000000, 3, float64(inflation.MaxYears)); !ok || got != wantMax {
		t.Errorf("RealMinor(100000000, 3, MaxYears) = %d, %v; want %d, true", got, ok, wantMax)
	}
}
