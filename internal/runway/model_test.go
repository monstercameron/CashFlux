// SPDX-License-Identifier: MIT

package runway

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestDaysAtBurnExactMonthRegression guards against float64 truncation where
// float64(290000) / (float64(290000) / 30.0) evaluated to 29.999999999999996
// and truncated to 29 days / 0 months instead of 30 days / 1 month.
func TestDaysAtBurnExactMonthRegression(t *testing.T) {
	for _, amount := range []int64{29, 2900, 290000, 490000, 580000, math.MaxInt64} {
		days, ok := DaysAtBurn(amount, amount)
		if !ok || days != 30 {
			t.Errorf("DaysAtBurn(%d, %d) = (%d, %v), want (30, true)", amount, amount, days, ok)
		}
		months, ok := MonthsAtBurn(amount, amount)
		if !ok || months != 1 {
			t.Errorf("MonthsAtBurn(%d, %d) = (%d, %v), want (1, true)", amount, amount, months, ok)
		}
	}
}

func TestRunwayMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "runway.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	checked := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 12 {
			t.Fatalf("runway.tsv line has %d fields, want 12", len(fields))
		}
		if fields[0] != "0" {
			continue
		}
		liquid, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		burn, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		wantDays, err := strconv.Atoi(fields[3])
		if err != nil {
			t.Fatal(err)
		}
		wantMonths, err := strconv.Atoi(fields[4])
		if err != nil {
			t.Fatal(err)
		}
		gotDays, ok := DaysAtBurn(liquid, burn)
		if !ok || gotDays != wantDays {
			t.Fatalf("DaysAtBurn(%d, %d) = (%d, %v), want (%d, true)", liquid, burn, gotDays, ok, wantDays)
		}
		gotMonths, ok := MonthsAtBurn(liquid, burn)
		if !ok || gotMonths != wantMonths {
			t.Fatalf("MonthsAtBurn(%d, %d) = (%d, %v), want (%d, true)", liquid, burn, gotMonths, ok, wantMonths)
		}
		checked++
	}
	if checked < 500 {
		t.Fatalf("checked only %d runway vectors, want >= 500", checked)
	}
}
