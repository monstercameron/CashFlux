// SPDX-License-Identifier: MIT

package reconcile

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// vectors reads a file written by formal/lean/generate/Accounts.lean, whose definitions are the
// ones the properties are proved about.
func vectors(t *testing.T, name string, fields int) [][]int64 {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", name))
	if err != nil {
		t.Fatal(err)
	}
	var out [][]int64
	for line := range strings.Lines(string(raw)) {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != fields {
			t.Fatalf("%s: %q has %d fields, want %d", name, line, len(parts), fields)
		}
		values := make([]int64, fields)
		for i, part := range parts {
			if values[i], err = strconv.ParseInt(part, 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		out = append(out, values)
	}
	if len(out) < 1000 {
		t.Fatalf("%s has only %d lines", name, len(out))
	}
	return out
}

func TestCorrectionMatchesTheProvedModel(t *testing.T) {
	for _, v := range vectors(t, "correction.tsv", 4) {
		convention := NegativeOwed
		if v[0] == 1 {
			convention = PositiveOwed
		}
		if got, err := Correction(v[1], v[2], convention); err != nil || got != v[3] {
			t.Errorf("Correction(%d, %d, %v) = %d, %v; the model says %d", v[1], v[2], convention, got, err, v[3])
		}
	}
}

func TestCorrectionRefusesWhatDoesNotFit(t *testing.T) {
	for _, tt := range []struct {
		booked, stated int64
		convention     Convention
	}{
		{1, math.MinInt64, AsStated},
		{-1, math.MaxInt64, NegativeOwed},
		{0, math.MinInt64, PositiveOwed},
	} {
		if got, err := Correction(tt.booked, tt.stated, tt.convention); !errors.Is(err, money.ErrOverflow) {
			t.Errorf("Correction(%d, %d, %v) = %d, %v; want money.ErrOverflow", tt.booked, tt.stated, tt.convention, got, err)
		}
	}
}
