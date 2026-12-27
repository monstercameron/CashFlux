// SPDX-License-Identifier: MIT

package credithealth

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestCreditHealthMatchesTheProvedModel compares UtilScore, BandFor,
// PaymentRecord.Score, and Cross against formal/lean/CashFlux/HealthScoreModel.lean
// via formal/lean/vectors/health-score.tsv (kind 1).
func TestCreditHealthMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "health-score.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	scoreBands := []Band{BandCritical, BandNeedsWork, BandFair, BandGood, BandExcellent}
	utilBands := []UtilBand{BandUtilNoData, BandUtilBest, BandUtilGood, BandUtilFair, BandUtilPoor, BandUtilWorst}

	checked := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 33 {
			t.Fatalf("health-score.tsv line has %d fields, want 33", len(fields))
		}
		if fields[0] != "1" {
			continue
		}
		v := make([]int, 15)
		for j := range 15 {
			v[j], err = strconv.Atoi(fields[j])
			if err != nil {
				t.Fatalf("field %d: %v", j, err)
			}
		}

		utilPct, scoreForBand := v[1], v[2]
		paid, judged := v[3], v[4]
		fromPct, toPct := v[5], v[6]

		wantUtilScore := v[7]
		wantBand := scoreBands[v[8]]
		wantPayScore := v[9]
		wantCrossed := v[10] == 1
		wantFromBand := utilBands[v[11]]
		wantToBand := utilBands[v[12]]
		wantWorsened := v[13] == 1
		wantImproved := v[14] == 1

		if got := UtilScore(utilPct); got != wantUtilScore {
			t.Fatalf("vector %d: UtilScore(%d) = %d, want %d", checked, utilPct, got, wantUtilScore)
		}
		if got := BandFor(scoreForBand); got != wantBand {
			t.Fatalf("vector %d: BandFor(%d) = %q, want %q", checked, scoreForBand, got, wantBand)
		}
		if got := (PaymentRecord{Paid: paid, Judged: judged}).Score(); got != wantPayScore {
			t.Fatalf("vector %d: PaymentRecord{%d/%d}.Score() = %d, want %d", checked, paid, judged, got, wantPayScore)
		}
		c, crossed := Cross(fromPct, toPct)
		if crossed != wantCrossed {
			t.Fatalf("vector %d: Cross(%d, %d) crossed=%v, want %v", checked, fromPct, toPct, crossed, wantCrossed)
		}
		if crossed {
			if c.From != wantFromBand || c.To != wantToBand ||
				c.Worsened() != wantWorsened || c.Improved() != wantImproved {
				t.Fatalf("vector %d: Cross(%d, %d) = (%q->%q, wors=%v impr=%v), want (%q->%q, wors=%v impr=%v)",
					checked, fromPct, toPct, c.From, c.To, c.Worsened(), c.Improved(),
					wantFromBand, wantToBand, wantWorsened, wantImproved)
			}
		}
		checked++
	}
	if checked < 400 {
		t.Fatalf("checked only %d credithealth vectors, want >= 400", checked)
	}
}
