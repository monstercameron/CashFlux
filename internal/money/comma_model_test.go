// SPDX-License-Identifier: MIT

package money_test

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// The results come from the Lean model in formal/lean/CashFlux/DecimalComma.lean.
func TestPointDecimalsMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile("../../formal/lean/vectors/decimal-comma.tsv")
	if err != nil {
		t.Fatal(err)
	}
	changed, refused := 0, 0
	for line := range strings.Lines(string(raw)) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		decimals, err := strconv.Atoi(f[1])
		if err != nil || len(f) != 3 {
			t.Fatalf("%q: %v", line, err)
		}
		got, err := money.PointDecimals(f[0], decimals)
		if got != f[2] || (err != nil) != (f[2] == "") || err != nil && !errors.Is(err, money.ErrSeparators) {
			t.Fatalf("%q with %d decimals: %q, %v, want %q", f[0], decimals, got, err, f[2])
		}
		if err != nil {
			refused++
		} else if got != f[0] {
			changed++
		}
	}
	if changed < 500 || refused < 20 {
		t.Errorf("%d numbers were changed and %d refused: the model has too few of them", changed, refused)
	}
}
