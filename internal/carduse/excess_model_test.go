// SPDX-License-Identifier: MIT

package carduse

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestExcessMatchesTheProvedModel compares carduse.Excess against CashFlux.DebtPages.cardExcess
// via formal/lean/vectors/debt-pages-misc.tsv (kind 5).
func TestExcessMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "debt-pages-misc.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for i, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) == 0 || parts[0] != "5" {
			continue
		}
		if len(parts) != 4 {
			t.Fatalf("line %d: got %d fields, want 4", i+1, len(parts))
		}
		owed, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			t.Fatalf("line %d owed: %v", i+1, err)
		}
		limit, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			t.Fatalf("line %d limit: %v", i+1, err)
		}
		want, err := strconv.ParseInt(parts[3], 10, 64)
		if err != nil {
			t.Fatalf("line %d want: %v", i+1, err)
		}
		if got := Excess(owed, limit); got != want {
			t.Errorf("line %d: Excess(%d, %d) = %d, want %d", i+1, owed, limit, got, want)
		}
		checked++
	}
	if checked < 50 {
		t.Fatalf("checked only %d kind-5 vectors, want >= 50", checked)
	}
}
