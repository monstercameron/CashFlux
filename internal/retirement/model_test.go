// SPDX-License-Identifier: MIT

package retirement

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// vectors calls check with the numbers of each line of a file written by
// formal/lean/generate/Retirement.lean. The definitions behind them are the ones whose properties
// are proved.
func vectors(t *testing.T, name string, fields int, check func(v []int64)) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", name))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%s has only %d lines", name, len(lines))
	}
	for i, line := range lines {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != fields {
			t.Fatalf("%s line %d has %d fields, want %d", name, i+1, len(parts), fields)
		}
		v := make([]int64, fields)
		for j, part := range parts {
			if v[j], err = strconv.ParseInt(part, 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		check(v)
	}
}

func percents(returns, prices int64) Assumptions {
	return Assumptions{ReturnPct: float64(returns) / 100, InflationPct: float64(prices) / 100}
}

func TestDrawdownMatchesTheProvedModel(t *testing.T) {
	vectors(t, "drawdown.tsv", 9, func(v []int64) {
		plan := Spending{BalanceMinor: v[0], AnnualMinor: v[1], YearsUntil: int(v[2]), HorizonYears: int(v[3])}
		d := RunDrawdown(plan, percents(v[4], v[5]))
		if !d.Known || d.LastsYears != int(v[6]) || d.Depleted != (v[6] < v[3]) ||
			d.EndingNominalMinor != v[7] || d.EndingRealMinor != v[8] {
			t.Errorf("%+v at %d/%d lasts %d years and leaves %d (%d today), known %v; the model says %d, %d, %d",
				plan, v[4], v[5], d.LastsYears, d.EndingNominalMinor, d.EndingRealMinor, d.Known, v[6], v[7], v[8])
		}
		for i, year := range d.Years {
			if year.NominalMinor < 0 || year.WithdrawnMinor < 0 || year.Index != i {
				t.Fatalf("%+v: year %d is %+v", plan, i, year)
			}
		}
	})
}

func TestYearsToFIMatchTheProvedModel(t *testing.T) {
	vectors(t, "independence.tsv", 6, func(v []int64) {
		years, ok := YearsToFI(v[0], v[1], v[2], percents(v[3], v[4]))
		if !ok {
			years = -1
		}
		if int64(years) != v[5] {
			t.Errorf("from %d with %d a year to %d at %d/%d: %d years; the model says %d", v[0], v[1], v[2], v[3], v[4], years, v[5])
		}
	})
}

// An amount that does not fit is refused, not shown as something else.
func TestRetirementRefusesWhatDoesNotFit(t *testing.T) {
	huge := Assumptions{ReturnPct: 900, InflationPct: 900}
	if p := Project(1<<60, 0, 30, huge); p.Known {
		t.Errorf("an overflowing projection is known: %+v", p)
	}
	if p := Project(0, 1<<62, 3, Assumptions{}); p.Known {
		t.Errorf("overflowing contributions are known: %+v", p)
	}
	for _, plan := range []Spending{
		{BalanceMinor: 100, AnnualMinor: 1 << 60, YearsUntil: 20, HorizonYears: 5},
		{BalanceMinor: 1 << 60, AnnualMinor: 1, HorizonYears: 60},
		{BalanceMinor: 100, AnnualMinor: 1, YearsUntil: -1, HorizonYears: 5},
		{BalanceMinor: 100, AnnualMinor: 1, YearsUntil: MaxYears + 1, HorizonYears: 5},
		{BalanceMinor: -1, AnnualMinor: 1, HorizonYears: 5},
	} {
		if d := RunDrawdown(plan, huge); d.Known {
			t.Errorf("%+v is known: %+v", plan, d)
		}
	}
	if _, ok := YearsToFI(1, 1<<62, 1<<62+2, Assumptions{ReturnPct: 5}); ok {
		// One year brings it to 1<<62 + 1, one short; the next does not fit.
		t.Error("an overflowing balance reached a target")
	}
	if _, ok := (Spending{AnnualMinor: 1, YearsUntil: -1}).FirstYearMinor(huge); ok {
		t.Error("spending that started in the past has a first year")
	}
	if first, ok := (Spending{AnnualMinor: 6_000_000, YearsUntil: 1}).FirstYearMinor(Assumptions{InflationPct: 3}); !ok || first != 6_180_000 {
		t.Errorf("60,000 at 3%% costs %d after a year, want 6180000", first)
	}
}
