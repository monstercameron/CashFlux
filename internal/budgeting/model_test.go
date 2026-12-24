// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

// vectors reads a file written by formal/lean/generate/Budgets.lean, whose definitions are the ones
// the properties are proved about. A field is a list of numbers.
func vectors(t *testing.T, name string, fields int) [][][]int64 {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", name))
	if err != nil {
		t.Fatal(err)
	}
	var out [][][]int64
	for line := range strings.Lines(string(raw)) {
		parts := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		if len(parts) != fields {
			t.Fatalf("%s: %q has %d fields, want %d", name, line, len(parts), fields)
		}
		row := make([][]int64, fields)
		for i, part := range parts {
			for _, number := range strings.FieldsFunc(part, func(r rune) bool { return r == ',' }) {
				value, err := strconv.ParseInt(number, 10, 64)
				if err != nil {
					t.Fatal(err)
				}
				row[i] = append(row[i], value)
			}
		}
		out = append(out, row)
	}
	if len(out) < 1000 {
		t.Fatalf("%s has only %d lines", name, len(out))
	}
	return out
}

func TestAdjustedLimitMatchesTheProvedModel(t *testing.T) {
	for _, v := range vectors(t, "adjust.tsv", 3) {
		if got, err := AdjustedLimitBPS(v[0][0], v[1][0]); err != nil || got != v[2][0] {
			t.Errorf("AdjustedLimitBPS(%d, %d) = %d, %v; the model says %d", v[0][0], v[1][0], got, err, v[2][0])
		}
	}
}

func TestCoverSplitMatchesTheProvedModel(t *testing.T) {
	for _, v := range vectors(t, "cover.tsv", 6) {
		need, pins, weights, caps := v[0][0], v[1], v[2], v[3]
		want := map[string]int64{}
		var sources []CoverSplitInput
		short := need
		for i, limit := range pins {
			id := fmt.Sprintf("pin%d", i)
			sources = append(sources, CoverSplitInput{ID: id, Cap: limit, Pinned: true})
			want[id] = v[4][i]
			short -= v[4][i]
		}
		for i, limit := range caps {
			id := fmt.Sprintf("source%d", i)
			sources = append(sources, CoverSplitInput{ID: id, Cap: limit, Weight: int(weights[i])})
			want[id] = v[5][i]
			short -= v[5][i]
		}
		got, gotShort := CoverSplit(need, sources)
		if gotShort != short {
			t.Fatalf("CoverSplit(%d, %v) is short %d; the model says %d", need, sources, gotShort, short)
		}
		for id, amount := range want {
			if got[id] != amount {
				t.Fatalf("CoverSplit(%d, %v) = %v; the model says %v", need, sources, got, want)
			}
		}
	}
}

func TestRolloverChainMatchesTheProvedModel(t *testing.T) {
	for _, v := range vectors(t, "carry.tsv", 4) {
		periods := make([]RolloverPeriod, len(v[1]))
		for i := range periods {
			periods[i] = RolloverPeriod{
				Start: time.Date(2026, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC),
				Base:  money.New(v[1][i], "USD"), Spend: money.New(v[2][i], "USD"),
			}
		}
		chain, err := BuildRolloverChain(periods, int(v[0][0]))
		if err != nil {
			t.Fatal(err)
		}
		for i, state := range chain {
			if state.CarryOut.Amount != v[3][i] {
				t.Fatalf("limit %d, plans %v, spending %v: period %d ends with %d; the model says %d", v[0][0], v[1], v[2], i, state.CarryOut.Amount, v[3][i])
			}
		}
	}
}

func TestDeliverMatchesTheProvedModel(t *testing.T) {
	for _, v := range vectors(t, "deliver.tsv", 3) {
		if got := slices.Concat(Deliver(v[0], v[1])...); !slices.Equal(got, v[2]) {
			t.Errorf("Deliver(%v, %v) = %v; the model says %v", v[0], v[1], got, v[2])
		}
	}
}

func TestUsualMatchesTheProvedModel(t *testing.T) {
	for _, v := range vectors(t, "usual.tsv", 2) {
		if got, err := usualOf(v[0]); err != nil || got != v[1][0] {
			t.Errorf("usualOf(%v) = %d, %v; the model says %d", v[0], got, err, v[1][0])
		}
	}
}

func TestFitMatchesTheProvedModel(t *testing.T) {
	for _, v := range vectors(t, "fit.tsv", 4) {
		if got, err := FitRest(v[0][0], v[1][0], v[2]); err != nil || !slices.Equal(got, v[3]) {
			t.Errorf("FitRest(%d, %d, %v) = %v, %v; the model says %v", v[0][0], v[1][0], v[2], got, err, v[3])
		}
	}
	if got, err := FitRest(5, 0, []int64{0, 0}); err != nil || !slices.Equal(got, []int64{0, 0}) {
		t.Errorf("nothing to share it by: %v, %v", got, err)
	}
}

func TestTheRestMatchesTheProvedModel(t *testing.T) {
	for _, v := range vectors(t, "rest.tsv", 3) {
		if got, err := Rest(v[0][0], v[1][0]); err != nil || got != v[2][0] {
			t.Errorf("Rest(%d, %d) = %d, %v; the model says %d", v[0][0], v[1][0], got, err, v[2][0])
		}
	}
	if _, err := Rest(-2, math.MaxInt64); err == nil {
		t.Error("a rest that no amount can hold is not refused")
	}
}
