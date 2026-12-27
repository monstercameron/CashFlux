// SPDX-License-Identifier: MIT

package payoff

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestMonthsPrefixMatchesTheProvedModel compares payoff.Months (including non-clearing and
// growing plans with paid-ahead amounts and fixed terms) against CashFlux.DebtPages
// via formal/lean/vectors/debt-pages-misc.tsv (kind 4).
func TestMonthsPrefixMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "debt-pages-misc.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for i, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) == 0 || parts[0] != "4" {
			continue
		}
		if len(parts) != 17 {
			t.Fatalf("line %d: got %d fields, want 17", i+1, len(parts))
		}
		v := make([]int64, 17)
		for j, s := range parts {
			if v[j], err = strconv.ParseInt(s, 10, 64); err != nil {
				t.Fatalf("line %d col %d: %v", i+1, j+1, err)
			}
		}
		strategy := Snowball
		if v[1] == 1 {
			strategy = Avalanche
		}
		debts := []Debt{
			{ID: "0", Name: "D0", Balance: v[4], AprPercent: float64(v[5]) / 100, MinPayment: v[6], Ahead: v[7], Term: int(v[8])},
			{ID: "1", Name: "D1", Balance: v[9], AprPercent: float64(v[10]) / 100, MinPayment: v[11], Ahead: v[12], Term: int(v[13])},
		}
		outcomes, err := Months(debts, v[2], strategy, int(v[3]))
		if err != nil {
			t.Fatalf("line %d: Months: %v", i+1, err)
		}
		var gotInt, gotPaid, gotLeft int64
		for _, o := range outcomes {
			gotInt += o.Interest
			gotPaid += o.Paid
			if len(o.Rows) > 0 {
				gotLeft += o.Rows[len(o.Rows)-1].Left
			}
		}
		if gotInt != v[14] || gotPaid != v[15] || gotLeft != v[16] {
			t.Errorf("line %d: got (int=%d paid=%d left=%d), want (%d %d %d)",
				i+1, gotInt, gotPaid, gotLeft, v[14], v[15], v[16])
		}
		if gotPaid+gotLeft != v[4]+v[9]+gotInt {
			t.Errorf("line %d: conservation failed: paid(%d)+left(%d) != owed(%d)+int(%d)",
				i+1, gotPaid, gotLeft, v[4]+v[9], gotInt)
		}
		checked++
	}
	if checked < 30 {
		t.Fatalf("checked only %d kind-4 vectors, want >= 30", checked)
	}
}
