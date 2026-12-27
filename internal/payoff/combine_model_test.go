// SPDX-License-Identifier: MIT

package payoff

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestConsolidationSchedulesMatchTheProvedModel compares BuildPlanChecked on
// pairs of saved and consolidated payoff schedules (with origination fees,
// fixed-term settlement, and carried-over ahead payments) against the Lean
// model in formal/lean/CashFlux/Debt.lean (runPlan, combined_schedule_difference)
// via formal/lean/vectors/debt-combine.tsv.
func TestConsolidationSchedulesMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "debt-combine.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 300 {
		t.Fatalf("debt-combine.tsv has only %d lines, want >= 300", len(lines))
	}

	bothEnded := 0
	for i, line := range lines {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != 26 {
			t.Fatalf("debt-combine.tsv line %d has %d fields, want 26", i+1, len(parts))
		}
		v := make([]int64, 26)
		for j, s := range parts {
			v[j], err = strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", i+1, j, err)
			}
		}

		strategy := Snowball
		if v[0] == 1 {
			strategy = Avalanche
		}
		extra := v[1]
		kept := Debt{ID: "0", Name: "Kept", Balance: v[2], AprPercent: float64(v[3]) / 100, MinPayment: v[4], Ahead: v[5]}
		r1 := Debt{ID: "1", Name: "R1", Balance: v[6], AprPercent: float64(v[7]) / 100, MinPayment: v[8], Ahead: v[9]}
		r2 := Debt{ID: "2", Name: "R2", Balance: v[10], AprPercent: float64(v[11]) / 100, MinPayment: v[12], Ahead: v[13]}
		fee, loanRate, loanTerm, wantLoanMin := v[14], v[15], int(v[16]), v[17]

		loanBal := r1.Balance + r2.Balance + fee
		gotLoanMin, err := LevelPayment(loanBal, float64(loanRate)/100, loanTerm)
		if err != nil {
			t.Fatalf("line %d: LevelPayment: %v", i+1, err)
		}
		if gotLoanMin != wantLoanMin {
			t.Fatalf("line %d: LevelPayment = %d, want %d", i+1, gotLoanMin, wantLoanMin)
		}

		saved, savedOK, err := BuildPlanChecked([]Debt{kept, r1, r2}, extra, strategy)
		if err != nil {
			t.Fatalf("line %d: saved BuildPlanChecked: %v", i+1, err)
		}
		wantSavedEnds := v[18] == 1
		if savedOK != wantSavedEnds ||
			(savedOK && (int64(saved.Months) != v[19] || saved.TotalInterest != v[20] || saved.TotalPaid != v[21])) {
			t.Fatalf("line %d: saved = (ok=%v months=%d interest=%d paid=%d), want (ok=%v months=%d interest=%d paid=%d)",
				i+1, savedOK, saved.Months, saved.TotalInterest, saved.TotalPaid,
				wantSavedEnds, v[19], v[20], v[21])
		}

		origBudget := extra + kept.MinPayment + r1.MinPayment + r2.MinPayment
		newMinSum := kept.MinPayment + gotLoanMin
		newExtra := max(int64(0), origBudget-newMinSum)
		loan := Debt{
			ID:         "3",
			Name:       "Loan",
			Balance:    loanBal,
			AprPercent: float64(loanRate) / 100,
			MinPayment: gotLoanMin,
			Term:       loanTerm,
		}
		gone := Debt{Ahead: r1.Ahead + r2.Ahead}

		next, nextOK, err := BuildPlanChecked([]Debt{kept, loan, gone}, newExtra, strategy)
		if err != nil {
			t.Fatalf("line %d: next BuildPlanChecked: %v", i+1, err)
		}
		wantNextEnds := v[22] == 1
		if nextOK != wantNextEnds ||
			(nextOK && (int64(next.Months) != v[23] || next.TotalInterest != v[24] || next.TotalPaid != v[25])) {
			t.Fatalf("line %d: next = (ok=%v months=%d interest=%d paid=%d), want (ok=%v months=%d interest=%d paid=%d)",
				i+1, nextOK, next.Months, next.TotalInterest, next.TotalPaid,
				wantNextEnds, v[23], v[24], v[25])
		}

		if savedOK && nextOK {
			bothEnded++
			if next.TotalPaid-saved.TotalPaid != (next.TotalInterest+fee)-saved.TotalInterest {
				t.Fatalf("line %d: combined_schedule_difference violated: paid diff %d != (interest'+fee)-interest %d",
					i+1, next.TotalPaid-saved.TotalPaid, (next.TotalInterest+fee)-saved.TotalInterest)
			}
		}
	}
	if bothEnded < 100 {
		t.Fatalf("only %d vectors ended in both schedules, want >= 100", bothEnded)
	}
}
