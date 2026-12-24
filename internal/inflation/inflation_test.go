// SPDX-License-Identifier: MIT

package inflation

import (
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The figures come from the Lean model.
func TestInTodayMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/prices.tsv")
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
		pct := float64(n[1]) / 100 // float: a percentage with two decimals
		got, err := InToday(n[0], pct, int(n[2])*12)
		if err != nil || got != n[3] {
			t.Fatalf("%d at %v%% in %d years = %d, %v, want %d", n[0], pct, n[2], got, err, n[3])
		}
	}
}

func TestPartsOfAYear(t *testing.T) {
	// 1.03^(1/2) = 1.014889...: 100,000.00 in six months is worth 98,532.93 today.
	if got, err := InToday(10000000, 3, 6); err != nil || got != 9853293 {
		t.Errorf("six months = %d, %v", got, err)
	}
	last := int64(math.MaxInt64)
	for months := 0; months <= 30; months++ {
		got, err := InToday(10000000, 3, months)
		if err != nil || got >= last {
			t.Fatalf("after %d months %d, %v is not below %d", months, got, err, last)
		}
		last = got
	}
}

func TestWithoutInflationNothingChanges(t *testing.T) {
	for _, amount := range []int64{0, 12345, -12345, math.MaxInt64, math.MinInt64} {
		if got, err := InToday(amount, 0, 480); err != nil || got != amount {
			t.Errorf("InToday(%d) = %d, %v", amount, got, err)
		}
		if got, err := InToday(amount, 3, 0); err != nil || got != amount {
			t.Errorf("InToday(%d) now = %d, %v", amount, got, err)
		}
	}
}

func TestWhatCannotBeToldIsRefused(t *testing.T) {
	for _, bad := range []float64{-100, -150, 1001, math.NaN(), math.Inf(1)} {
		if _, err := InToday(10000, bad, 120); err == nil {
			t.Errorf("a rate of %v was accepted", bad)
		}
	}
	for _, months := range []int{-1, MaxYears*12 + 1} {
		if _, err := InToday(10000, 3, months); err == nil {
			t.Errorf("%d months were accepted", months)
		}
	}
	if _, err := InToday(math.MaxInt64, -50, 12); err == nil {
		t.Error("an amount that does not fit was returned")
	}
}

func TestYearsAreReadToTheMonth(t *testing.T) {
	want, err := InToday(3000000, 3, 97)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := RealMinor(3000000, 3, float64(97)/12); !ok || got != want {
		t.Errorf("RealMinor = %d, %v, want %d", got, ok, want)
	}
	for _, years := range []float64{-1, MaxYears + 1, math.NaN()} {
		if _, ok := RealMinor(3000000, 3, years); ok {
			t.Errorf("%v years were accepted", years)
		}
	}
}
