// SPDX-License-Identifier: MIT

package currency

import (
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// TestRebaseLowestTermsAndRoundTrip checks the lowest-terms and canonical-form
// theorems proved in formal/lean/CashFlux/MainCurrency.lean against Go's Rebase
// and money.Rate formatting on every vector in main-currency.tsv.
func TestRebaseLowestTermsAndRoundTrip(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "main-currency.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 600 {
		t.Fatalf("main-currency.tsv has %d lines, want 600", len(lines))
	}
	one := big.NewInt(1)
	for i, line := range lines {
		parts := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(parts) != 4 {
			t.Fatalf("line %d: %d fields, want 4", i+1, len(parts))
		}
		var rates [4]money.Rate
		for j, text := range parts {
			// Verify each fraction written by Lean's `lowest` has gcd(num, den) == 1.
			numText, denText, ok := strings.Cut(text, "/")
			if !ok {
				t.Fatalf("line %d field %d: %q is not num/den", i+1, j, text)
			}
			num, okN := new(big.Int).SetString(numText, 10)
			den, okD := new(big.Int).SetString(denText, 10)
			if !okN || !okD || den.Sign() <= 0 {
				t.Fatalf("line %d field %d: bad fraction %q", i+1, j, text)
			}
			if g := new(big.Int).GCD(nil, nil, num, den); g.Cmp(one) != 0 {
				t.Fatalf("line %d field %d: %q not in lowest terms (gcd=%s)", i+1, j, text, g)
			}
			if rates[j], err = money.ParseRate(text); err != nil {
				t.Fatalf("line %d field %d (%q): %v", i+1, j, text, err)
			}
		}

		got, err := Rebase("AAA", map[string]money.Rate{"BBB": rates[0], "CCC": rates[1]}, "CCC", rates[1])
		if err != nil {
			t.Fatalf("line %d: Rebase: %v", i+1, err)
		}
		// Exact canonical string representation matches lowest-terms fraction (or finite decimal).
		if got["BBB"].String() != rates[2].String() || got["AAA"].String() != rates[3].String() {
			t.Fatalf("line %d: got strings (%q, %q), want (%q, %q)",
				i+1, got["BBB"].String(), got["AAA"].String(), rates[2].String(), rates[3].String())
		}
		// Round-trip rebase back to AAA recovers exact canonical rates (lowest_rebase_back).
		back, err := Rebase("CCC", got, "AAA", got["AAA"])
		if err != nil {
			t.Fatalf("line %d: round-trip Rebase: %v", i+1, err)
		}
		if back["BBB"].Cmp(rates[0]) != 0 || back["BBB"].String() != rates[0].String() ||
			back["CCC"].Cmp(rates[1]) != 0 || back["CCC"].String() != rates[1].String() {
			t.Fatalf("line %d: round-trip drifted: got (%v, %v), want (%v, %v)",
				i+1, back["BBB"], back["CCC"], rates[0], rates[1])
		}
	}
}
