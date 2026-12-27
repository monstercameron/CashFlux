// SPDX-License-Identifier: MIT

package forecast

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestForecastMatchesTheProvedModel compares MonthlyNetChecked and ProjectChecked
// (including order independence and multi-month continuity) against
// formal/lean/CashFlux/Projections.lean via formal/lean/vectors/projections.tsv (kind 1).
func TestForecastMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "projections.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	checked := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 16 {
			t.Fatalf("projections.tsv line has %d fields, want 16", len(fields))
		}
		if fields[0] != "1" {
			continue
		}
		v := make([]int64, 16)
		for j, s := range fields {
			v[j], err = strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
		}

		start, months := v[1], int(v[2])
		recurring := []Recurring{
			{Label: "r0", Monthly: v[3]},
			{Label: "r1", Monthly: v[4]},
			{Label: "r2", Monthly: v[5]},
		}
		oneTimes := []OneTime{
			{Label: "o0", Month: int(v[6]), Amount: v[7]},
			{Label: "o1", Month: int(v[8]), Amount: v[9]},
			{Label: "o2", Month: int(v[10]), Amount: v[11]},
		}
		wantNet, wantFirst, wantMid, wantEnd := v[12], v[13], v[14], v[15]

		gotNet, err := MonthlyNetChecked(recurring)
		if err != nil || gotNet != wantNet {
			t.Fatalf("MonthlyNetChecked = (%d, %v), want (%d, nil)", gotNet, err, wantNet)
		}
		curve, err := ProjectChecked(start, recurring, oneTimes, months)
		if err != nil {
			t.Fatalf("ProjectChecked: %v", err)
		}
		if len(curve) != months {
			t.Fatalf("len(curve) = %d, want %d", len(curve), months)
		}
		if months > 0 {
			if curve[0] != wantFirst || curve[months/2] != wantMid || curve[months-1] != wantEnd {
				t.Fatalf("curve (first=%d mid=%d end=%d), want (%d %d %d)",
					curve[0], curve[months/2], curve[months-1], wantFirst, wantMid, wantEnd)
			}
		}

		// Permutation invariance: reverse both slices and verify identical curve.
		revRec := slices.Clone(recurring)
		slices.Reverse(revRec)
		revOT := slices.Clone(oneTimes)
		slices.Reverse(revOT)
		curveRev, err := ProjectChecked(start, revRec, revOT, months)
		if err != nil || !slices.Equal(curve, curveRev) {
			t.Fatalf("permutation changed forecast: %v vs %v (err=%v)", curve, curveRev, err)
		}

		// Multi-month continuity: split horizon into a + b months.
		if months >= 2 {
			a := months / 2
			b := months - a
			firstPart, err := ProjectChecked(start, recurring, oneTimes, a)
			if err != nil {
				t.Fatalf("first half: %v", err)
			}
			shifted := make([]OneTime, len(oneTimes))
			for i, o := range oneTimes {
				shifted[i] = OneTime{Label: o.Label, Month: o.Month - a, Amount: o.Amount}
			}
			secondPart, err := ProjectChecked(firstPart[a-1], recurring, shifted, b)
			if err != nil {
				t.Fatalf("second half: %v", err)
			}
			combined := append(slices.Clone(firstPart), secondPart...)
			if !slices.Equal(curve, combined) {
				t.Fatalf("split forecast drifted: %v vs %v", curve, combined)
			}
		}
		checked++
	}
	if checked < 300 {
		t.Fatalf("checked only %d forecast vectors, want >= 300", checked)
	}
}
