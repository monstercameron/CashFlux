// SPDX-License-Identifier: MIT

package subscriptions

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// TestDetectPriceChangesMatchesTheProvedModel verifies DetectPriceChanges (step detection,
// delta conservation, and exact half-away-from-zero percentChange) against every kind-1 row
// generated from formal/lean/CashFlux/PriceCreep.lean.
func TestDetectPriceChangesMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "price-creep.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	parseI64 := func(s string) int64 {
		t.Helper()
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return v
	}

	checked := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if f[0] != "1" {
			continue
		}
		if len(f) != 10 {
			t.Fatalf("line %d: got %d fields, want 10", lineNo, len(f))
		}
		var txns []domain.Transaction
		if f[1] != "" {
			for i, s := range strings.Split(f[1], ",") {
				amt := parseI64(s)
				// Monthly spacing on the 1st of each month guarantees cadence classification.
				txns = append(txns, charge("Plan", amt, d(2025, time.January, 1).AddDate(0, i, 0)))
			}
		}
		minCount := int(parseI64(f[2]))
		wantFound := f[3] == "1"
		wantOld, wantNew, wantDelta := parseI64(f[4]), parseI64(f[5]), parseI64(f[6])
		wantPct, wantOldRun, wantNewRun := int(parseI64(f[7])), int(parseI64(f[8])), int(parseI64(f[9]))

		changes, err := DetectPriceChanges(txns, usd(), minCount)
		if err != nil {
			t.Fatalf("line %d: DetectPriceChanges: %v", lineNo, err)
		}
		if !wantFound {
			if len(changes) != 0 {
				t.Fatalf("line %d: got %+v, want none", lineNo, changes)
			}
		} else {
			if len(changes) != 1 {
				t.Fatalf("line %d: got %d changes (%+v), want 1", lineNo, len(changes), changes)
			}
			c := changes[0]
			if c.OldAmount != wantOld || c.NewAmount != wantNew || c.Delta != wantDelta ||
				c.PercentChange != wantPct || c.OldRun != wantOldRun || c.NewRun != wantNewRun {
				t.Fatalf("line %d: got %+v, want old=%d new=%d delta=%d pct=%d runs=%d/%d",
					lineNo, c, wantOld, wantNew, wantDelta, wantPct, wantOldRun, wantNewRun)
			}
		}
		checked++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 200 {
		t.Fatalf("checked only %d DetectPriceChanges vectors, want >= 200", checked)
	}
}
