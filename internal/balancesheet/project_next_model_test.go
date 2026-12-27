// SPDX-License-Identifier: MIT

package balancesheet

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

func paceInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

func paceCSV(t *testing.T, text string) []int64 {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]int64, len(parts))
	for i, p := range parts {
		out[i] = paceInt64(t, p)
	}
	return out
}

func monthPoint(monthIdx int64, dayOfMonth int, net int64) Point {
	y := int(monthIdx / 12)
	m := time.Month(monthIdx%12 + 1)
	d := dayOfMonth
	// Clamp day 31 to the month's last day so the date stays in month m.
	last := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if d > last {
		d = last
	}
	return Point{At: time.Date(y, m, d, 0, 0, 0, 0, time.UTC), NetMinor: net}
}

func checkPaceRow(t *testing.T, row int, f []string) {
	t.Helper()
	if len(f) != 8 {
		t.Fatalf("row %d: kind 0 has %d fields, want 8", row, len(f))
	}
	rawPts := strings.Split(f[1], ",")
	want := PaceNext{
		OK:             paceInt64(t, f[2]) == 1,
		Stalled:        paceInt64(t, f[3]) == 1,
		ValueMinor:     paceInt64(t, f[4]),
		Months:         int(paceInt64(t, f[5])),
		PerMonthMinor:  paceInt64(t, f[6]),
		LookbackMonths: int(paceInt64(t, f[7])),
	}
	// Check both 1st-of-month and month-end (day 31) cutoffs.
	for _, dom := range []int{1, 31} {
		pts := make([]Point, 0, len(rawPts))
		for _, item := range rawPts {
			kv := strings.Split(item, ":")
			if len(kv) != 2 {
				t.Fatalf("row %d: bad point %q", row, item)
			}
			pts = append(pts, monthPoint(paceInt64(t, kv[0]), dom, paceInt64(t, kv[1])))
		}
		got := projectNext(pts)
		if got != want {
			t.Errorf("row %d (dom=%d): projectNext = %+v, want %+v", row, dom, got, want)
		}
		if len(pts) >= 2 {
			if pace := BuildPace(pts).Next; pace != want {
				t.Errorf("row %d (dom=%d): BuildPace.Next = %+v, want %+v", row, dom, pace, want)
			}
		}
		if got.OK {
			now := pts[len(pts)-1].NetMinor
			prev := now + int64(got.Months-1)*got.PerMonthMinor
			at := now + int64(got.Months)*got.PerMonthMinor
			if !(prev < got.ValueMinor && got.ValueMinor <= at) {
				t.Errorf("row %d: month %d is not first reaching %d from %d at %d/mo (prev=%d, at=%d)",
					row, got.Months, got.ValueMinor, now, got.PerMonthMinor, prev, at)
			}
		}
	}
}

// TestProjectNextMatchesTheProvedModel compares projectNext, BuildPace.Next, nextRoundAbove,
// decadeOf, and Shares against formal/lean/CashFlux/InvestmentPages.lean via
// formal/lean/vectors/investment-pages-pace.tsv.
func TestProjectNextMatchesTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "investment-pages-pace.tsv")
	if len(rows) < 100 {
		t.Fatalf("investment-pages-pace.tsv has only %d lines", len(rows))
	}
	var paceCount, shareCount int
	for i, line := range rows {
		f := strings.Split(line, "\t")
		switch paceInt64(t, f[0]) {
		case 0:
			paceCount++
			checkPaceRow(t, i+1, f)
		case 1:
			shareCount++
			if len(f) != 4 {
				t.Fatalf("row %d: kind 1 has %d fields, want 4", i+1, len(f))
			}
			parts, total, want := paceCSV(t, f[1]), paceInt64(t, f[2]), paceCSV(t, f[3])
			if got := Shares(parts, total); !slices.Equal(got, want) {
				t.Errorf("row %d: Shares(%v, %d) = %v, want %v", i+1, parts, total, got, want)
			}
		default:
			t.Fatalf("row %d: unknown kind %s", i+1, f[0])
		}
	}
	if paceCount < 100 || shareCount < 5 {
		t.Fatalf("unexpected row counts: pace=%d share=%d", paceCount, shareCount)
	}
}
