// SPDX-License-Identifier: MIT

package healthscore

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestHealthScoreMatchesTheProvedModel compares Evaluate, Points, and BandFor
// against formal/lean/CashFlux/HealthScoreModel.lean via
// formal/lean/vectors/health-score.tsv (kind 0).
func TestHealthScoreMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "health-score.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	bands := []Band{BandCritical, BandNeedsWork, BandFair, BandGood, BandExcellent, BandNoData}

	checked := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 33 {
			t.Fatalf("health-score.tsv line has %d fields, want 33", len(fields))
		}
		if fields[0] != "0" {
			continue
		}
		v := make([]int, 33)
		for j, s := range fields {
			v[j], err = strconv.Atoi(s)
			if err != nil {
				t.Fatalf("field %d: %v", j, err)
			}
		}

		in := Inputs{
			TooSoon:            v[1] == 1,
			HasIncome:          v[2] == 1,
			SpentOnly:          v[3] == 1,
			Overspent:          v[4] == 1,
			SavingsRatePct:     v[5],
			HasLiquidData:      v[6] == 1,
			EmergencyMonths:    float64(v[7]) / 10.0,
			HasLiabilities:     v[8] == 1,
			ObligationRatioPct: v[9],
			HasBudgets:         v[10] == 1,
			BudgetAdherencePct: v[11],
			HasCredit:          v[12] == 1,
			AggUtilizationPct:  v[13],
			HasNWTrend:         v[14] == 1,
			NWTrendPct:         float64(v[15]) / 10.0,
		}

		wantScore := v[16]
		wantBand := bands[v[17]]
		wantNegCF := v[18] == 1
		wantAppl := v[19]
		wantDeducted := v[20]

		res := Evaluate(in)
		if res.Score != wantScore || res.Band != wantBand || res.NegativeCashFlow != wantNegCF || res.ApplicableCount != wantAppl {
			t.Fatalf("vector %d: Evaluate = (score=%d band=%q negCF=%v appl=%d), want (%d %q %v %d)",
				checked, res.Score, res.Band, res.NegativeCashFlow, res.ApplicableCount,
				wantScore, wantBand, wantNegCF, wantAppl)
		}
		if res.Band != BandNoData && BandFor(res.Score) != wantBand {
			t.Fatalf("vector %d: BandFor(%d) = %q, want %q", checked, res.Score, BandFor(res.Score), wantBand)
		}

		shares, deducted := Points(res)
		if deducted != wantDeducted {
			t.Fatalf("vector %d: Points deducted = %d, want %d", checked, deducted, wantDeducted)
		}
		if res.Band == BandNoData {
			if len(shares) != 0 {
				t.Fatalf("vector %d: BandNoData returned %d shares", checked, len(shares))
			}
		} else {
			if len(shares) != res.ApplicableCount {
				t.Fatalf("vector %d: len(shares) = %d, want %d", checked, len(shares), res.ApplicableCount)
			}
			sumOf, sumPts := 0, 0
			for i, sh := range shares {
				wantOf, wantPts := v[21+2*i], v[22+2*i]
				if sh.Of != wantOf || sh.Points != wantPts {
					t.Fatalf("vector %d share %d (%s): got (%d of %d), want (%d of %d)",
						checked, i, sh.Key, sh.Points, sh.Of, wantPts, wantOf)
				}
				sumOf += sh.Of
				sumPts += sh.Points
			}
			if sumOf != 100 || sumPts-deducted != res.Score {
				t.Fatalf("vector %d: shares (%d of %d) - %d != score %d",
					checked, sumPts, sumOf, deducted, res.Score)
			}
		}
		checked++
	}
	if checked < 400 {
		t.Fatalf("checked only %d healthscore vectors, want >= 400", checked)
	}
}
