// SPDX-License-Identifier: MIT

package split

import (
	"bufio"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func parseCSVInt64(t *testing.T, text string) []int64 {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]int64, len(parts))
	for i, part := range parts {
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			t.Fatalf("parse %q: %v", part, err)
		}
		out[i] = n
	}
	return out
}

// TestSplitsMatchTheProvedModel verifies internal/split against the vectors
// produced by formal/lean/generate/Splits.lean (CashFlux.Splits).
func TestSplitsMatchTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "splits.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	weightRows, percentRows := 0, 0
	scanner := bufio.NewScanner(file)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		fields := strings.Split(strings.TrimSuffix(scanner.Text(), "\r"), "\t")
		switch fields[0] {
		case "weights":
			if len(fields) != 4 {
				t.Fatalf("line %d: weights row has %d fields, want 4", lineNo, len(fields))
			}
			weightRows++
			amount, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				t.Fatalf("line %d: amount: %v", lineNo, err)
			}
			weights := parseCSVInt64(t, fields[2])
			want := parseCSVInt64(t, fields[3])

			// Exact conservation of signed parts.
			var wantSum int64
			for _, p := range want {
				wantSum += p
			}
			if wantSum != amount {
				t.Fatalf("line %d: vector parts sum to %d, want %d", lineNo, wantSum, amount)
			}

			// Non-negative totals must match split.ByWeights directly.
			if amount >= 0 {
				members := make([]WeightedMember, len(weights))
				for i, w := range weights {
					members[i] = WeightedMember{MemberID: strconv.Itoa(i), Weight: w}
				}
				shares := ByWeights(amount, members)
				got := make([]int64, len(shares))
				for i, s := range shares {
					got[i] = s.Amount
				}
				if !slices.Equal(got, want) {
					t.Fatalf("line %d: ByWeights(%d, %v) = %v, want %v", lineNo, amount, weights, got, want)
				}
			}

			// All signed amounts with cleaned non-negative weights must match money.Allocate.
			clean := make([]int64, len(weights))
			for i, w := range weights {
				if w > 0 {
					clean[i] = w
				}
			}
			gotAlloc, err := money.Allocate(amount, clean)
			if err != nil {
				t.Fatalf("line %d: money.Allocate(%d, %v): %v", lineNo, amount, clean, err)
			}
			if !slices.Equal(gotAlloc, want) {
				t.Fatalf("line %d: money.Allocate(%d, %v) = %v, want %v", lineNo, amount, clean, gotAlloc, want)
			}

		case "percents":
			if len(fields) != 4 {
				t.Fatalf("line %d: percents row has %d fields, want 4", lineNo, len(fields))
			}
			percentRows++
			amount, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				t.Fatalf("line %d: amount: %v", lineNo, err)
			}
			bps := parseCSVInt64(t, fields[2])
			want := parseCSVInt64(t, fields[3])

			got, err := ByPercents(amount, bps)
			if err != nil {
				t.Fatalf("line %d: ByPercents(%d, %v): %v", lineNo, amount, bps, err)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("line %d: ByPercents(%d, %v) = %v, want %v", lineNo, amount, bps, got, want)
			}
			if !Balanced(amount, got) {
				t.Fatalf("line %d: Balanced(%d, %v) = false", lineNo, amount, got)
			}

			// Reconcile(..., true) agrees whenever no share rounds to zero.
			hasZero := slices.Contains(want, 0)
			rec, err := Reconcile(amount, bps, true)
			if hasZero {
				if !errors.Is(err, ErrTooSmall) {
					t.Fatalf("line %d: Reconcile(%d, %v, true) err = %v, want ErrTooSmall", lineNo, amount, bps, err)
				}
			} else {
				if err != nil || !slices.Equal(rec, want) {
					t.Fatalf("line %d: Reconcile(%d, %v, true) = %v, %v; want %v", lineNo, amount, bps, rec, err, want)
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if weightRows < 300 || percentRows < 250 {
		t.Fatalf("too few vectors checked: weights=%d percents=%d", weightRows, percentRows)
	}
}

func TestByWeightsOverflowAndConservation(t *testing.T) {
	// Product total*weight overflows int64 without wide intermediates.
	got := ByWeights(math.MaxInt64, []WeightedMember{{"a", 5000}, {"b", 5000}})
	if len(got) != 2 || got[0].Amount != 4611686018427387904 || got[1].Amount != 4611686018427387903 {
		t.Fatalf("ByWeights(MaxInt64, 5000:5000) = %+v", got)
	}
	if got[0].Amount+got[1].Amount != math.MaxInt64 {
		t.Fatalf("sum lost cents: %d + %d != %d", got[0].Amount, got[1].Amount, math.MaxInt64)
	}

	// Sum of positive weights itself exceeds MaxInt64 (big.Int fallback path).
	bigWeights := []WeightedMember{{"a", math.MaxInt64}, {"b", math.MaxInt64}, {"c", -10}}
	gotBig := ByWeights(101, bigWeights)
	if len(gotBig) != 3 || gotBig[0].Amount != 51 || gotBig[1].Amount != 50 || gotBig[2].Amount != 0 {
		t.Fatalf("ByWeights(101, MaxInt64:MaxInt64:-10) = %+v, want [51 50 0]", gotBig)
	}
}

func TestByPercentsRejectsNegativeAndOverflow(t *testing.T) {
	if _, err := ByPercents(-100, []int64{5000, 5000}); err == nil {
		t.Fatal("ByPercents accepted negative total")
	}
	// Signed int64 wraparound: MaxInt64 + MaxInt64 + 10002 == 10000 in 64-bit two's complement.
	if _, err := ByPercents(100, []int64{math.MaxInt64, math.MaxInt64, 10002}); err == nil {
		t.Fatal("ByPercents accepted overflowing basis-point sum")
	}
	got, err := ByPercents(math.MaxInt64, []int64{5000, 5000})
	if err != nil {
		t.Fatalf("ByPercents(MaxInt64, 5000:5000): %v", err)
	}
	if len(got) != 2 || got[0] != 4611686018427387904 || got[1] != 4611686018427387903 {
		t.Fatalf("ByPercents(MaxInt64, 5000:5000) = %v", got)
	}
}

func TestBalancedRejectsNegativeValues(t *testing.T) {
	if Balanced(100, []int64{150, -50}) {
		t.Fatal("Balanced accepted negative split line")
	}
	if Balanced(-100, []int64{-100}) {
		t.Fatal("Balanced accepted negative target")
	}
	if !Balanced(0, []int64{0, 0}) {
		t.Fatal("Balanced rejected zero target with zero lines")
	}
}
