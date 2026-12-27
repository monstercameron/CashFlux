// SPDX-License-Identifier: MIT

package acctproject

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestProjectionsMatchTheProvedModel compares Project, Series, and FirstNegative
// (including intra-day order independence) against formal/lean/CashFlux/Projections.lean
// via formal/lean/vectors/projections.tsv (kind 0).
func TestProjectionsMatchTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "projections.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	asOf := time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)
	checked := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 16 {
			t.Fatalf("projections.tsv line has %d fields, want 16", len(fields))
		}
		if fields[0] != "0" {
			continue
		}
		v := make([]int64, 16)
		for j, s := range fields {
			v[j], err = strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
		}

		start := v[1]
		horizon := int(v[2])
		drivers := make([]Driver, 4)
		for i := range 4 {
			drivers[i] = Driver{
				Label:  fmt.Sprintf("d%d", i),
				Date:   asOf.AddDate(0, 0, int(v[3+2*i])),
				Amount: v[4+2*i],
			}
		}
		wantLow, wantLowDay, wantEnd, wantFirstNeg, wantSumIn := v[11], int(v[12]), v[13], int(v[14]), v[15]

		proj, err := Project(start, asOf, drivers, horizon)
		if err != nil {
			t.Fatalf("Project(%d, h=%d): %v", start, horizon, err)
		}
		if proj.Low != wantLow || !proj.LowDate.Equal(asOf.AddDate(0, 0, wantLowDay)) || proj.End != wantEnd {
			t.Fatalf("Project(%d, h=%d) = (low=%d on %s, end=%d), want (low=%d on +%d, end=%d)",
				start, horizon, proj.Low, proj.LowDate.Format("2006-01-02"), proj.End,
				wantLow, wantLowDay, wantEnd)
		}

		negDate, hasNeg, err := proj.FirstNegative(asOf)
		if err != nil {
			t.Fatalf("FirstNegative: %v", err)
		}
		if wantFirstNeg < 0 {
			if hasNeg {
				t.Fatalf("FirstNegative = %s, want none", negDate.Format("2006-01-02"))
			}
		} else {
			if !hasNeg || !negDate.Equal(asOf.AddDate(0, 0, wantFirstNeg)) {
				t.Fatalf("FirstNegative = (%v, %s), want (true, +%d)", hasNeg, negDate.Format("2006-01-02"), wantFirstNeg)
			}
		}

		// Same-day / overall driver permutation invariance: reverse driver order and relabel inversely.
		rev := slices.Clone(drivers)
		slices.Reverse(rev)
		for i := range rev {
			rev[i].Label = fmt.Sprintf("z%d", i)
		}
		projRev, err := Project(start, asOf, rev, horizon)
		if err != nil {
			t.Fatalf("Project reversed: %v", err)
		}
		if projRev.Low != proj.Low || !projRev.LowDate.Equal(proj.LowDate) || projRev.End != proj.End {
			t.Fatalf("order affected Project: orig=(%d,%s,%d) rev=(%d,%s,%d)",
				proj.Low, proj.LowDate, proj.End, projRev.Low, projRev.LowDate, projRev.End)
		}
		negRev, hasNegRev, err := projRev.FirstNegative(asOf)
		if err != nil || hasNegRev != hasNeg || !negRev.Equal(negDate) {
			t.Fatalf("order affected FirstNegative: orig=(%v,%s) rev=(%v,%s)", hasNeg, negDate, hasNegRev, negRev)
		}

		ser, err := proj.Series(asOf, horizon)
		if err != nil {
			t.Fatalf("Series: %v", err)
		}
		serRev, err := projRev.Series(asOf, horizon)
		if err != nil {
			t.Fatalf("Series reversed: %v", err)
		}
		if horizon <= 0 {
			if len(ser) != 0 || len(serRev) != 0 {
				t.Fatalf("non-positive horizon produced %d points", len(ser))
			}
		} else {
			if len(ser) != horizon+1 || len(serRev) != horizon+1 {
				t.Fatalf("Series len = %d, want %d", len(ser), horizon+1)
			}
			var sumIn, sumOut int64
			prev := start
			for i, pt := range ser {
				if pt != serRev[i] {
					t.Fatalf("day %d Series depended on driver order: %+v vs %+v", i, pt, serRev[i])
				}
				if pt.Balance-prev != pt.In-pt.Out {
					t.Fatalf("day %d balance equation failed: %d - %d != %d - %d", i, pt.Balance, prev, pt.In, pt.Out)
				}
				sumIn += pt.In
				sumOut += pt.Out
				prev = pt.Balance
			}
			if ser[len(ser)-1].Balance != proj.End {
				t.Fatalf("Series last balance %d != Project.End %d", ser[len(ser)-1].Balance, proj.End)
			}
			if sumIn != wantSumIn || start+sumIn-sumOut != proj.End {
				t.Fatalf("Series conservation: sumIn=%d (want %d), start+in-out=%d != end=%d",
					sumIn, wantSumIn, start+sumIn-sumOut, proj.End)
			}
		}
		checked++
	}
	if checked < 300 {
		t.Fatalf("checked only %d acctproject vectors, want >= 300", checked)
	}
}
