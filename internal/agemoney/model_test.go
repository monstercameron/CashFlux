// SPDX-License-Identifier: MIT

package agemoney

import (
	"bufio"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAgeOfMoneyMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "age-of-money.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	base := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	roundCount, computeCount := 0, 0

	lines := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); lines++ {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 18 {
			t.Fatalf("age-of-money.tsv line %d has %d fields, want 18", lines+1, len(fields))
		}
		var v [18]int64
		for i, f := range fields {
			v[i], err = strconv.ParseInt(f, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", lines+1, i+1, err)
			}
		}

		switch v[0] {
		case 0: // fast-path vs big.Int rounding equivalence
			w, m, wantFast, wantBig := v[1], v[2], v[3], v[4]
			fast := weightedAmount{small: w}.rounded(m)
			wide := weightedAmount{wide: big.NewInt(w)}.rounded(m)
			if fast != wantFast || wide != wantBig || fast != wide {
				t.Fatalf("line %d: rounded(%d, %d) fast=%d wide=%d, want (%d, %d)",
					lines+1, w, m, fast, wide, wantFast, wantBig)
			}
			roundCount++

		case 1: // Compute on 5 flows
			win, maxA := int(v[1]), int(v[2])
			flows := []Flow{
				{Date: base.AddDate(0, 0, int(v[3])), AmountMinor: v[4]},
				{Date: base.AddDate(0, 0, int(v[5])), AmountMinor: v[6]},
				{Date: base.AddDate(0, 0, int(v[7])), AmountMinor: v[8]},
				{Date: base.AddDate(0, 0, int(v[9])), AmountMinor: v[10]},
				{Date: base.AddDate(0, 0, int(v[11])), AmountMinor: v[12]},
			}
			wantDays := int(v[13])
			wantReady := v[14] == 1
			wantTotalAged := v[15]
			wantWinCount := int(v[16])
			wantCapped := v[17] == 1

			got := Compute(flows, Opts{Window: win, MaxAgeDays: maxA})
			if got.Overflow {
				t.Fatalf("line %d: unexpected overflow: %+v", lines+1, got)
			}
			if got.Days != wantDays || got.Ready != wantReady || got.TotalAgedMinor != wantTotalAged ||
				got.WindowCount != wantWinCount || got.Capped != wantCapped {
				t.Fatalf("line %d: Compute = (days=%d ready=%v aged=%d cnt=%d cap=%v), want (%d %v %d %d %v)",
					lines+1, got.Days, got.Ready, got.TotalAgedMinor, got.WindowCount, got.Capped,
					wantDays, wantReady, wantTotalAged, wantWinCount, wantCapped)
			}
			computeCount++

		default:
			t.Fatalf("line %d: unexpected kind %d", lines+1, v[0])
		}
	}
	if roundCount < 400 || computeCount < 700 {
		t.Fatalf("too few vectors: round=%d compute=%d", roundCount, computeCount)
	}
}
