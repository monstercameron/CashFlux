// SPDX-License-Identifier: MIT

package domain

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestRateHistoryMatchesTheProvedModel compares Account.WithRateChange and Account.RateAPROn
// against every vector generated from formal/lean/CashFlux/Loans.lean.
func TestRateHistoryMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "loan-rate-history.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("loan-rate-history.tsv has only %d lines", len(lines))
	}
	epoch := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	dayOf := func(off int64) time.Time { return epoch.AddDate(0, 0, int(off)) }

	for i, line := range lines {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != 13 {
			t.Fatalf("line %d: got %d fields, want 13", i+1, len(parts))
		}
		v := make([]int64, 13)
		for j, p := range parts {
			if v[j], err = strconv.ParseInt(p, 10, 64); err != nil {
				t.Fatalf("line %d col %d: %v", i+1, j+1, err)
			}
		}
		acct := Account{ID: "loan", Class: ClassLiability, Type: TypeLoan, Currency: "USD"}
		if v[0] >= 0 {
			acct = acct.WithRateAPR(float64(v[0]) / 100)
		}
		acct = acct.WithRateChange(float64(v[2])/100, dayOf(v[1]))
		if v[3] >= 0 {
			acct = acct.WithRateChange(float64(v[4])/100, dayOf(v[3]))
		}
		for q := range 4 {
			probe := dayOf(v[5+q])
			want := v[9+q]
			got, ok := acct.RateAPROn(probe)
			if want < 0 {
				if ok || got != 0 {
					t.Fatalf("line %d probe %d (day +%d): RateAPROn = (%v, %v), want (0, false); history=%+v",
						i+1, q, v[5+q], got, ok, acct.RateHistory)
				}
				continue
			}
			wantAPR := float64(want) / 100
			if !ok || got != wantAPR {
				t.Fatalf("line %d probe %d (day +%d): RateAPROn = (%v, %v), want (%v, true); history=%+v",
					i+1, q, v[5+q], got, ok, wantAPR, acct.RateHistory)
			}
		}
	}
}
