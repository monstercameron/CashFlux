// SPDX-License-Identifier: MIT

package emergencyfund

import (
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestEmergencyFundMatchesTheProvedModel checks every row emitted by
// formal/lean/generate/EmergencyFund.lean against the Go implementation in
// internal/emergencyfund, asserting exact parity and core conservation / bounds.
func TestEmergencyFundMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "emergency-fund.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), "\n")
	if len(lines) < 1000 {
		t.Fatalf("emergency-fund.tsv has only %d lines, want >= 1000", len(lines))
	}
	for i, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) != 15 {
			t.Fatalf("line %d: got %d fields, want 15", i+1, len(fields))
		}
		v := make([]int64, 15)
		for j, f := range fields {
			if v[j], err = strconv.ParseInt(f, 10, 64); err != nil {
				t.Fatalf("line %d col %d: %v", i+1, j, err)
			}
		}
		fixed, essentialSpend := v[0], v[1]
		targetMonths := int(v[2])
		reserves, prior, pct := v[3], v[4], int(v[5])
		wantEssential, wantThree, wantSix := v[6], v[7], v[8]
		wantTarget, wantShortfall := v[9], v[10]
		wantRunwayMo, wantRunwayTe, wantCovPct := v[11], v[12], v[13]
		wantDrifted := v[14] == 1

		basis := Basis{FixedMonthlyMinor: fixed, EssentialSpendMonthlyMinor: essentialSpend, Currency: "USD"}

		em, err := basis.EssentialMonthlyMinorChecked()
		if err != nil || em != wantEssential {
			t.Fatalf("line %d: EssentialMonthlyMinorChecked(%+v) = %d, %v; want %d", i+1, basis, em, err, wantEssential)
		}
		if got := basis.EssentialMonthlyMinor(); got != wantEssential {
			t.Fatalf("line %d: EssentialMonthlyMinor = %d, want %d", i+1, got, wantEssential)
		}

		sizing, err := SizeChecked(basis)
		if err != nil || sizing.EssentialMonthly.Amount != wantEssential ||
			sizing.ThreeMonth.Amount != wantThree || sizing.SixMonth.Amount != wantSix {
			t.Fatalf("line %d: SizeChecked(%+v) = %+v, %v; want em=%d 3mo=%d 6mo=%d",
				i+1, basis, sizing, err, wantEssential, wantThree, wantSix)
		}
		if unchk := Size(basis); unchk != sizing {
			t.Fatalf("line %d: Size = %+v, SizeChecked = %+v", i+1, unchk, sizing)
		}

		st, err := Evaluate(basis, reserves, targetMonths)
		if err != nil {
			t.Fatalf("line %d: Evaluate(%+v, %d, %d) failed: %v", i+1, basis, reserves, targetMonths, err)
		}
		if st.EssentialMonthlyMinor != wantEssential || st.TargetMonths != targetMonths ||
			st.TargetMinor != wantTarget || st.ShortfallMinor != wantShortfall {
			t.Fatalf("line %d: Evaluate = %+v; want em=%d m=%d tgt=%d sf=%d",
				i+1, st, wantEssential, targetMonths, wantTarget, wantShortfall)
		}

		// Shortfall conservation invariants (checked with big.Int so sums never overflow).
		bRes, bTgt, bSf := big.NewInt(reserves), big.NewInt(st.TargetMinor), big.NewInt(st.ShortfallMinor)
		bSum := new(big.Int).Add(bRes, bSf)
		if bSum.Cmp(bTgt) < 0 {
			t.Fatalf("line %d: reserves + shortfall < target (%d + %d < %d)", i+1, reserves, st.ShortfallMinor, st.TargetMinor)
		}
		if reserves <= st.TargetMinor && bSum.Cmp(bTgt) != 0 {
			t.Fatalf("line %d: reserves + shortfall != target (%d + %d != %d)", i+1, reserves, st.ShortfallMinor, st.TargetMinor)
		}
		if (st.ShortfallMinor == 0) != (reserves >= st.TargetMinor) {
			t.Fatalf("line %d: shortfall=0 (%v) != reserves>=target (%v)", i+1, st.ShortfallMinor == 0, reserves >= st.TargetMinor)
		}

		// Runway months & tenths parity + bounds.
		if wantRunwayMo < 0 {
			if st.HasRunway || st.RunwayMonths != 0 || st.RunwayTenths != 0 {
				t.Fatalf("line %d: expected undefined runway, got %+v", i+1, st)
			}
		} else {
			if !st.HasRunway || st.RunwayMonths != wantRunwayMo || st.RunwayTenths != wantRunwayTe {
				t.Fatalf("line %d: runway = (%v, %d mo, %d tenths), want (true, %d, %d)",
					i+1, st.HasRunway, st.RunwayMonths, st.RunwayTenths, wantRunwayMo, wantRunwayTe)
			}
			if st.RunwayMonths != st.RunwayTenths/10 {
				t.Fatalf("line %d: runwayMonths (%d) != runwayTenths/10 (%d)", i+1, st.RunwayMonths, st.RunwayTenths/10)
			}
			if reserves <= 0 && (st.RunwayMonths != 0 || st.RunwayTenths != 0) {
				t.Fatalf("line %d: non-positive reserves %d gave non-zero runway %+v", i+1, reserves, st)
			}
		}

		// Coverage percentage parity + 100% conservation equivalence.
		if wantCovPct < 0 {
			if st.HasCoverage || st.CoveragePct != 0 {
				t.Fatalf("line %d: expected undefined coverage, got %+v", i+1, st)
			}
		} else {
			if !st.HasCoverage || st.CoveragePct != wantCovPct {
				t.Fatalf("line %d: coverage = (%v, %d%%), want (true, %d%%)",
					i+1, st.HasCoverage, st.CoveragePct, wantCovPct)
			}
			if (st.CoveragePct >= 100) != (st.ShortfallMinor == 0) {
				t.Fatalf("line %d: coverage>=100 (%d) disagrees with shortfall==0 (%d)", i+1, st.CoveragePct, st.ShortfallMinor)
			}
		}

		// DriftExceeds parity.
		if got := DriftExceeds(prior, em, pct); got != wantDrifted {
			t.Fatalf("line %d: DriftExceeds(%d, %d, %d) = %v, want %v", i+1, prior, em, pct, got, wantDrifted)
		}
	}
}
