// SPDX-License-Identifier: MIT

package goalinterest

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func yield(t *testing.T, apy float64) money.Rate {
	t.Helper()
	r, err := Yield(apy)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func project(t *testing.T, current, monthly, target int64, growth money.Rate) Projection {
	t.Helper()
	p, err := Project(current, monthly, target, growth)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A yield is what a year brings. Each of the twelve months is rounded to a cent, which can move the
// result by half a cent each.
func TestAYearBringsTheYield(t *testing.T) {
	for apy, want := range map[float64]int64{5: 1_050_000, 4.4: 1_044_000, 7: 1_070_000, 0.01: 1_000_100} {
		p := project(t, 1_000_000, 0, want-6, yield(t, apy))
		if p.Months != 12 || p.FinalMinor > want+6 {
			t.Errorf("10,000.00 at %v%%: %+v, want %d after 12 months", apy, p, want)
		}
	}
}

func TestProject(t *testing.T) {
	none := money.Rate{}
	tests := []struct {
		name                     string
		current, monthly, target int64
		growth                   money.Rate
		want                     Projection
	}{
		{"without a yield the months are counted", 0, 100_00, 1000_00, none, Projection{true, 9, 10, 1000_00, 1000_00, 0}},
		{"a part of a month counts as one", 0, 300_00, 1000_00, none, Projection{true, 3, 4, 1200_00, 1200_00, 0}},
		{"the amount of this month is enough", 900_00, 100_00, 1000_00, yield(t, 5), Projection{true, 0, 1, 1000_00, 1000_00, 0}},
		{"already there", 1000_00, 100_00, 1000_00, yield(t, 4.4), Projection{Reached: true, FinalMinor: 1000_00, ContributedMinor: 1000_00}},
		{"no target", 0, 100_00, 0, yield(t, 4.4), Projection{Reached: true}},
		{"nothing saved and no yield", 100_00, 0, 1000_00, none, Projection{}},
		{"interest too small to be a cent", 5, 0, 1000_00, yield(t, 5), Projection{}},
		{"more than a hundred years", 0, 1, 1202, none, Projection{}},
		{"exactly a hundred years", 0, 1, 1201, none, Projection{true, 1200, 1201, 1201, 1201, 0}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := project(t, tc.current, tc.monthly, tc.target, tc.growth); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// An expected return stays a nominal rate: 12% a year is 1% a month.
func TestReturnIsAddedInTwelfths(t *testing.T) {
	r, err := Return(1200)
	if err != nil {
		t.Fatal(err)
	}
	if p := project(t, 1_000_000, 0, 1_020_100, r); p.Months != 2 || p.FinalMinor != 1_020_100 {
		t.Errorf("two months at 12%%: %+v", p)
	}
}

func TestWhatDoesNotFitIsRefused(t *testing.T) {
	if _, err := Project(math.MaxInt64-1, 5, math.MaxInt64, money.Rate{}); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a balance that does not fit: %v", err)
	}
	if _, err := Project(math.MaxInt64/2, 0, math.MaxInt64, yield(t, 1e6)); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("interest that does not fit: %v", err)
	}
	if _, err := Project(0, -1, 10, money.Rate{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a negative amount: %v", err)
	}
	if _, err := Project(1, 1, 10, yield(t, -5)); !errors.Is(err, ErrInvalid) {
		t.Errorf("a yield that takes away: %v", err)
	}
	for _, bad := range []float64{math.NaN(), -101} {
		if _, err := Yield(bad); !errors.Is(err, money.ErrInvalidRate) {
			t.Errorf("yield %v: %v", bad, err)
		}
	}
}

// The numbers come from formal/lean/generate/SavingGrowth.lean.
func TestProjectMatchesTheProvedModel(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "goal-growth.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("only %d lines", len(lines))
	}
	for i, line := range lines {
		var v [7]int64
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != len(v) {
			t.Fatalf("line %d has %d fields", i+1, len(parts))
		}
		for j, part := range parts {
			if v[j], err = strconv.ParseInt(part, 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		p := project(t, v[0], v[1], v[2], yield(t, float64(v[3])/100))
		if v[4] < 0 {
			if p.Reached {
				t.Errorf("%v is reached: %+v", v, p)
			}
			continue
		}
		contributed := v[0] + v[1]*(v[4]+1)
		if !p.Reached || int64(p.Months) != v[4] || p.FinalMinor != v[5] || p.InterestMinor != v[6] || p.ContributedMinor != contributed {
			t.Errorf("%v: %+v, want %d contributed", v, p, contributed)
		}
	}
}
