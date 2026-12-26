// SPDX-License-Identifier: MIT

package pricecreep

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPreview(t *testing.T) {
	// Entertainment: $200 limit, $196 spent, price up $10/mo → 98% then 103%.
	imp := Preview("Entertainment", "USD", 200_00, 196_00, 10_00, true)
	if !imp.HasBudget {
		t.Fatalf("should have budget")
	}
	if imp.BeforePct != 98 {
		t.Fatalf("before = %d, want 98", imp.BeforePct)
	}
	if imp.AfterPct != 103 {
		t.Fatalf("after = %d, want 103", imp.AfterPct)
	}
	if imp.SuggestedLimitMinor != 210_00 {
		t.Fatalf("suggested limit = %d, want 21000", imp.SuggestedLimitMinor)
	}
}

func TestPreviewNoBudget(t *testing.T) {
	imp := Preview("", "USD", 0, 0, 10_00, false)
	if imp.HasBudget || imp.BeforePct != 0 || imp.AfterPct != 0 {
		t.Fatalf("no-budget preview should be zeroed: %+v", imp)
	}
}

func TestPreviewZeroLimit(t *testing.T) {
	imp := Preview("X", "USD", 0, 500, 100, true)
	if imp.HasBudget {
		t.Fatalf("zero limit means no usable budget")
	}
}

func TestPreviewNegativeSpentRounding(t *testing.T) {
	// Regression test: previously (n*100 + d/2)/d biased negative numerators toward zero
	// (e.g. -5000/20000 returned -24 instead of -25, and -1/200 returned 0 instead of -1).
	imp := Preview("Refunds", "USD", 200_00, -50_00, 10_00, true)
	if !imp.HasBudget || imp.BeforePct != -25 || imp.AfterPct != -20 || imp.SuggestedLimitMinor != 210_00 {
		t.Fatalf("negative spent preview = %+v, want before=-25 after=-20 suggested=21000", imp)
	}
	tie := Preview("HalfTie", "USD", 200, -1, 2, true)
	if !tie.HasBudget || tie.BeforePct != -1 || tie.AfterPct != 1 {
		t.Fatalf("half-away-from-zero ties = %+v, want before=-1 after=1", tie)
	}
	exact := Preview("ExactNeg", "USD", 100, -100, 50, true)
	if !exact.HasBudget || exact.BeforePct != -100 || exact.AfterPct != -50 {
		t.Fatalf("exact negative multiple = %+v, want before=-100 after=-50", exact)
	}
}

func TestPreviewLargeAmountsNoOverflow(t *testing.T) {
	// Regression test: previously n*100 overflowed int64 when n >= MaxInt64/100.
	const huge = int64(100_000_000_000_000_000) // 1e17
	imp, err := PreviewChecked("Huge", "USD", huge, huge, huge/10, true)
	if err != nil {
		t.Fatalf("PreviewChecked huge amounts failed: %v", err)
	}
	if !imp.HasBudget || imp.BeforePct != 100 || imp.AfterPct != 110 || imp.SuggestedLimitMinor != huge+huge/10 {
		t.Fatalf("huge preview = %+v, want before=100 after=110", imp)
	}
}

func TestPreviewCheckedOverflow(t *testing.T) {
	if _, err := PreviewChecked("B", "USD", 100, math.MaxInt64, 1, true); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("spent+delta overflow err = %v, want ErrOverflow", err)
	}
	if _, err := PreviewChecked("B", "USD", math.MaxInt64, 0, 1, true); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("limit+delta overflow err = %v, want ErrOverflow", err)
	}
	if _, err := PreviewChecked("B", "USD", 1, math.MaxInt64/10, 0, true); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("pct overflow err = %v, want ErrOverflow", err)
	}
	// Preview must not leak wrapped percentages or limits on overflow.
	imp := Preview("B", "USD", math.MaxInt64, 0, 1, true)
	if imp.HasBudget || imp.BeforePct != 0 || imp.AfterPct != 0 || imp.SuggestedLimitMinor != 0 {
		t.Fatalf("Preview leaked values on overflow: %+v", imp)
	}
}

func TestExceedsThresholdOverflowAndEdges(t *testing.T) {
	cases := []struct {
		name     string
		previous int64
		current  int64
		bps      int64
		want     bool
	}{
		{"zero prior never flags", 0, 1000, 0, false},
		{"negative prior never flags", -100, 1000, 0, false},
		{"negative bps never flags", 1000, 2000, -1, false},
		{"unchanged never flags", 1000, 1000, 0, false},
		{"dropped never flags", 1000, 999, 0, false},
		{"zero bps flags +1", 1000, 1001, 0, true},
		{"exact 1% boundary does not flag", 10000, 10100, 100, false},
		{"1% plus 1 minor unit flags", 10000, 10101, 100, true},
		{"large exact 1% no int64 overflow", 500_000_000_000_000_000, 505_000_000_000_000_000, 100, false},
		{"large above 1% no int64 overflow", 500_000_000_000_000_000, 505_000_000_000_000_001, 100, true},
		{"near MaxInt64 zero bps flags", math.MaxInt64 - 1, math.MaxInt64, 0, true},
		{"near MaxInt64 1 bps does not flag", math.MaxInt64 - 1, math.MaxInt64, 1, false},
	}
	for _, tc := range cases {
		if got := ExceedsThreshold(tc.previous, tc.current, tc.bps); got != tc.want {
			t.Errorf("%s: ExceedsThreshold(%d, %d, %d) = %v, want %v",
				tc.name, tc.previous, tc.current, tc.bps, got, tc.want)
		}
	}
}

func TestDeltaAndAnnualImpactErrors(t *testing.T) {
	if _, err := Delta(-1, math.MaxInt64); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("Delta overflow err = %v, want ErrOverflow", err)
	}
	if _, err := YearlyDelta(100, 0); !errors.Is(err, ErrInvalidPeriods) {
		t.Fatalf("YearlyDelta zero periods err = %v, want ErrInvalidPeriods", err)
	}
	if _, err := YearlyDelta(100, -12); !errors.Is(err, ErrInvalidPeriods) {
		t.Fatalf("YearlyDelta negative periods err = %v, want ErrInvalidPeriods", err)
	}
	if _, err := YearlyDelta(math.MaxInt64, 2); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("YearlyDelta overflow err = %v, want ErrOverflow", err)
	}
	if _, err := AnnualImpact(100, 200, 0); !errors.Is(err, ErrInvalidPeriods) {
		t.Fatalf("AnnualImpact zero periods err = %v, want ErrInvalidPeriods", err)
	}
	if _, err := AnnualImpact(-1, math.MaxInt64, 1); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("AnnualImpact delta overflow err = %v, want ErrOverflow", err)
	}
	got, err := AnnualImpact(1000, 1250, 12)
	if err != nil || got != 3000 {
		t.Fatalf("AnnualImpact(1000, 1250, 12) = %d, %v; want 3000, nil", got, err)
	}
}
