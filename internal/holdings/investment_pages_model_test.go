// SPDX-License-Identifier: MIT

package holdings

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

func parsePairs(t *testing.T, text string) [][2]int64 {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([][2]int64, 0, len(parts))
	for _, p := range parts {
		kv := strings.Split(p, ":")
		if len(kv) != 2 {
			t.Fatalf("bad pair %q", p)
		}
		out = append(out, [2]int64{parseInt64(t, kv[0]), parseInt64(t, kv[1])})
	}
	return out
}

func parseInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

func parseCSV(t *testing.T, text string) []int64 {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]int64, len(parts))
	for i, p := range parts {
		out[i] = parseInt64(t, p)
	}
	return out
}

func checkTWRRow(t *testing.T, row int, f []string, origin time.Time) {
	t.Helper()
	if len(f) != 5 {
		t.Fatalf("row %d: kind 0 has %d fields, want 5", row, len(f))
	}
	var worths []Worth
	for _, p := range parsePairs(t, f[1]) {
		worths = append(worths, Worth{Day: origin.AddDate(0, 0, int(p[0])), Amount: p[1]})
	}
	var flows []Flow
	for _, p := range parsePairs(t, f[2]) {
		flows = append(flows, Flow{Day: origin.AddDate(0, 0, int(p[0])), Amount: p[1]})
	}
	wantKind, wantTenths := parseInt64(t, f[3]), parseInt64(t, f[4])
	got, ok, err := TimeWeighted(worths, flows)
	switch wantKind {
	case 0:
		if err != nil || !ok || got != wantTenths {
			t.Errorf("row %d (TWR): got (%d, %v, %v), want (%d, true, nil)", row, got, ok, err, wantTenths)
		}
	case 1:
		if err != nil || ok {
			t.Errorf("row %d (TWR): got (%d, %v, %v), want not measurable", row, got, ok, err)
		}
	case 2:
		if ok || !errors.Is(err, ErrGap) {
			t.Errorf("row %d (TWR): got (%d, %v, %v), want ErrGap", row, got, ok, err)
		}
	default:
		t.Fatalf("row %d: unknown TWR kind %d", row, wantKind)
	}
}

func checkMWRRow(t *testing.T, row int, f []string, origin time.Time) {
	t.Helper()
	if len(f) != 9 {
		t.Fatalf("row %d: kind 1 has %d fields, want 9", row, len(f))
	}
	start := Worth{Day: origin.AddDate(0, 0, int(parseInt64(t, f[1]))), Amount: parseInt64(t, f[2])}
	end := Worth{Day: origin.AddDate(0, 0, int(parseInt64(t, f[3]))), Amount: parseInt64(t, f[4])}
	var flows []Flow
	for _, p := range parsePairs(t, f[5]) {
		flows = append(flows, Flow{Day: origin.AddDate(0, 0, int(p[0])), Amount: p[1]})
	}
	wantOK := parseInt64(t, f[6]) == 1
	wantLo, wantHi := parseInt64(t, f[7]), parseInt64(t, f[8])
	got, ok := MoneyWeighted(start, end, flows)
	if ok != wantOK {
		t.Errorf("row %d (MWR): got (%d, %v), want ok=%v [%d..%d]", row, got, ok, wantOK, wantLo, wantHi)
		return
	}
	if ok && (got < wantLo || got > wantHi) {
		t.Errorf("row %d (MWR): got %d outside Lean-proved bounds [%d, %d]", row, got, wantLo, wantHi)
	}
}

func checkShareRow(t *testing.T, row int, f []string) {
	t.Helper()
	if len(f) != 6 {
		t.Fatalf("row %d: kind 2 has %d fields, want 6", row, len(f))
	}
	got, ok, err := Share(parseInt64(t, f[1]), parseInt64(t, f[2]), parseInt64(t, f[3]))
	wantOK, wantVal := parseInt64(t, f[4]) == 1, parseInt64(t, f[5])
	if err != nil || ok != wantOK || (ok && got != wantVal) {
		t.Errorf("row %d (Share): got (%d, %v, %v), want (%d, %v, nil)", row, got, ok, err, wantVal, wantOK)
	}
}

func checkYearlyRow(t *testing.T, row int, f []string) {
	t.Helper()
	if len(f) != 6 {
		t.Fatalf("row %d: kind 3 has %d fields, want 6", row, len(f))
	}
	growth, days := parseInt64(t, f[1]), int(parseInt64(t, f[2]))
	withinYear := parseInt64(t, f[3]) == 1
	wantOK, wantVal := parseInt64(t, f[4]) == 1, parseInt64(t, f[5])
	from := day(2024, 1, 1)
	if !withinYear && days == 365 {
		from = day(2025, 1, 1)
	}
	got, ok := Yearly(growth, from, from.AddDate(0, 0, days))
	if ok != wantOK || (ok && got != wantVal) {
		t.Errorf("row %d (Yearly): got (%d, %v), want (%d, %v)", row, got, ok, wantVal, wantOK)
	}
}

// TestReturnsMatchTheProvedModel compares TimeWeighted, MoneyWeighted, Share, and Yearly against
// formal/lean/CashFlux/InvestmentPages.lean via formal/lean/vectors/investment-pages-returns.tsv,
// including all odd inputs (first-day payment, zero worth in between, sell-all/buy-back, payment
// larger than worth, single valuation, two payments on one day, JPY/KWD/large amounts).
func TestReturnsMatchTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "investment-pages-returns.tsv")
	if len(rows) < 200 {
		t.Fatalf("investment-pages-returns.tsv has only %d lines", len(rows))
	}
	origin := day(2026, 1, 1)
	var counts [4]int
	for i, line := range rows {
		f := strings.Split(line, "\t")
		kind := parseInt64(t, f[0])
		counts[kind]++
		switch kind {
		case 0:
			checkTWRRow(t, i+1, f, origin)
		case 1:
			checkMWRRow(t, i+1, f, origin)
		case 2:
			checkShareRow(t, i+1, f)
		case 3:
			checkYearlyRow(t, i+1, f)
		default:
			t.Fatalf("row %d: unknown kind %d", i+1, kind)
		}
	}
	if counts[0] < 100 || counts[1] < 70 || counts[2] < 5 || counts[3] < 5 {
		t.Fatalf("unexpected kind counts: %v", counts)
	}
}

// TestMixDistanceMatchesTheProvedModel compares Mix against formal/lean/CashFlux/InvestmentPages.lean
// and CashFlux/Investments.lean via formal/lean/vectors/investment-pages-mix.tsv, including finding
// R7-specialist-16-2's exact examples, refusals, no-targets mode, and direction agreement.
func TestMixDistanceMatchesTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "investment-pages-mix.tsv")
	if len(rows) < 100 {
		t.Fatalf("investment-pages-mix.tsv has only %d lines", len(rows))
	}
	for i, line := range rows {
		f := strings.Split(line, "\t")
		if len(f) != 6 {
			t.Fatalf("row %d: got %d fields, want 6", i+1, len(f))
		}
		values, targets := parseCSV(t, f[0]), parseCSV(t, f[1])
		wantOK := parseInt64(t, f[2]) == 1
		parts, ok, err := Mix(values, targets)
		if err != nil {
			t.Fatalf("row %d: unexpected error: %v", i+1, err)
		}
		if ok != wantOK {
			t.Fatalf("row %d: ok=%v, want %v (values=%v targets=%v)", i+1, ok, wantOK, values, targets)
		}
		if !ok {
			continue
		}
		var pcts, offs, moves []int64
		var pctSum, moveSum int64
		for _, p := range parts {
			pcts = append(pcts, p.Percent)
			offs = append(offs, p.Off)
			moves = append(moves, p.Move)
			pctSum += p.Percent
			moveSum += p.Move
			if (p.Off > 0 && p.Move < 0) || (p.Off < 0 && p.Move > 0) {
				t.Errorf("row %d: Off=%d and Move=%d disagree in direction", i+1, p.Off, p.Move)
			}
		}
		if pctSum != 100 {
			t.Errorf("row %d: percents sum to %d, want 100", i+1, pctSum)
		}
		if len(targets) == len(values) && moveSum != 0 {
			t.Errorf("row %d: moves sum to %d, want 0", i+1, moveSum)
		}
		if !slices.Equal(pcts, parseCSV(t, f[3])) ||
			!slices.Equal(offs, parseCSV(t, f[4])) ||
			!slices.Equal(moves, parseCSV(t, f[5])) {
			t.Errorf("row %d: got pcts=%v offs=%v moves=%v, want %s / %s / %s",
				i+1, pcts, offs, moves, f[3], f[4], f[5])
		}
	}
}
