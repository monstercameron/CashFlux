// SPDX-License-Identifier: MIT

package emergencyfund

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEssentialMonthlyMinor(t *testing.T) {
	cases := []struct {
		name  string
		basis Basis
		want  int64
	}{
		{"both", Basis{FixedMonthlyMinor: 190000, EssentialSpendMonthlyMinor: 100000, Currency: "USD"}, 290000},
		{"fixed only", Basis{FixedMonthlyMinor: 150000, Currency: "USD"}, 150000},
		{"negative clamped", Basis{FixedMonthlyMinor: -5000, EssentialSpendMonthlyMinor: 100000, Currency: "USD"}, 100000},
		{"zero", Basis{Currency: "USD"}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.basis.EssentialMonthlyMinor(); got != c.want {
				t.Fatalf("EssentialMonthlyMinor = %d, want %d", got, c.want)
			}
		})
	}
}

func TestEssentialMonthlyMinorChecked(t *testing.T) {
	cases := []struct {
		name  string
		basis Basis
		want  int64
		fails bool
	}{
		{name: "clamps negative components", basis: Basis{FixedMonthlyMinor: -1, EssentialSpendMonthlyMinor: 7}, want: 7},
		{name: "checked sum", basis: Basis{FixedMonthlyMinor: 12, EssentialSpendMonthlyMinor: 34}, want: 46},
		{name: "overflow", basis: Basis{FixedMonthlyMinor: math.MaxInt64, EssentialSpendMonthlyMinor: 1}, fails: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.basis.EssentialMonthlyMinorChecked()
			if tc.fails {
				if err == nil {
					t.Fatal("expected overflow")
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("EssentialMonthlyMinorChecked = %d, %v; want %d", got, err, tc.want)
			}
		})
	}
}

func TestSize(t *testing.T) {
	s := Size(Basis{FixedMonthlyMinor: 190000, EssentialSpendMonthlyMinor: 100000, Currency: "USD"})
	if s.EssentialMonthly.Amount != 290000 || s.EssentialMonthly.Currency != "USD" {
		t.Fatalf("essential = %+v", s.EssentialMonthly)
	}
	if s.ThreeMonth.Amount != 870000 {
		t.Fatalf("3mo = %d, want 870000", s.ThreeMonth.Amount)
	}
	if s.SixMonth.Amount != 1740000 {
		t.Fatalf("6mo = %d, want 1740000", s.SixMonth.Amount)
	}
}

func TestTargetFor(t *testing.T) {
	s := Size(Basis{FixedMonthlyMinor: 100000, Currency: "USD"})
	if got := s.TargetFor(LevelThree).Amount; got != 300000 {
		t.Fatalf("LevelThree = %d, want 300000", got)
	}
	if got := s.TargetFor(LevelSix).Amount; got != 600000 {
		t.Fatalf("LevelSix = %d, want 600000", got)
	}
	// Unknown level falls back to six-month.
	if got := s.TargetFor(Level(4)).Amount; got != 600000 {
		t.Fatalf("unknown level = %d, want 600000 fallback", got)
	}
	if got := s.TargetMinor(LevelThree); got != 300000 {
		t.Fatalf("TargetMinor = %d", got)
	}
}

func TestLevelValid(t *testing.T) {
	if !LevelThree.Valid() || !LevelSix.Valid() {
		t.Fatal("3 and 6 should be valid")
	}
	if Level(4).Valid() || Level(0).Valid() {
		t.Fatal("4 and 0 should be invalid")
	}
	if LevelThree.Months() != 3 || LevelSix.Months() != 6 {
		t.Fatal("Months mismatch")
	}
}

func TestDriftExceeds(t *testing.T) {
	cases := []struct {
		name           string
		prior, derived int64
		pct            int
		want           bool
	}{
		{"no prior basis", 0, 100000, 10, false},
		{"within threshold", 100000, 105000, 10, false},
		{"exactly at threshold", 100000, 110000, 10, false}, // strictly greater required
		{"over threshold up", 100000, 120000, 10, true},
		{"over threshold down", 100000, 85000, 10, true},
		{"negative pct", 100000, 200000, -1, false},
		{"large diff would overflow diff*100", 100_000_000_000_000_000, 200_000_000_000_000_000, 10, true},
		{"large prior unchanged would overflow prior*pct", 1_000_000_000_000_000_000, 1_000_000_000_000_000_000, 10, false},
		{"extreme negative derived no subtraction overflow", 1, math.MinInt64, 10, true},
		{"maxInt64 to minInt64", math.MaxInt64, math.MinInt64, 100, true},
		{"maxInt64 unchanged with huge pct", math.MaxInt64, math.MaxInt64, math.MaxInt, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DriftExceeds(c.prior, c.derived, c.pct); got != c.want {
				t.Fatalf("DriftExceeds(%d,%d,%d) = %v, want %v", c.prior, c.derived, c.pct, got, c.want)
			}
		})
	}
}

func TestSizeChecked(t *testing.T) {
	s, err := SizeChecked(Basis{FixedMonthlyMinor: 190000, EssentialSpendMonthlyMinor: 100000, Currency: "USD"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.EssentialMonthly.Amount != 290000 || s.ThreeMonth.Amount != 870000 || s.SixMonth.Amount != 1740000 {
		t.Fatalf("unexpected sizing: %+v", s)
	}
	for name, b := range map[string]Basis{
		"essential overflow": {FixedMonthlyMinor: math.MaxInt64, EssentialSpendMonthlyMinor: 1, Currency: "USD"},
		"three overflow":     {FixedMonthlyMinor: math.MaxInt64/3 + 1, Currency: "USD"},
		"six overflow":       {FixedMonthlyMinor: math.MaxInt64/6 + 1, Currency: "USD"},
	} {
		if _, err := SizeChecked(b); !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%s: got err=%v, want money.ErrOverflow", name, err)
		}
	}
}

func TestEvaluateEdgeCasesAndOverflows(t *testing.T) {
	// Zero essential expense: no division by zero; runway and coverage marked unavailable.
	st, err := Evaluate(Basis{Currency: "USD"}, 50000, 6)
	if err != nil {
		t.Fatalf("zero expense failed: %v", err)
	}
	if st.EssentialMonthlyMinor != 0 || st.TargetMinor != 0 || st.ShortfallMinor != 0 ||
		st.HasRunway || st.HasCoverage || st.RunwayMonths != 0 || st.RunwayTenths != 0 || st.CoveragePct != 0 {
		t.Fatalf("unexpected zero-expense status: %+v", st)
	}

	// Negative targetMonths clamps to 0: runway still defined, coverage unavailable.
	st, err = Evaluate(Basis{FixedMonthlyMinor: 100000, Currency: "USD"}, 250000, -3)
	if err != nil {
		t.Fatalf("negative months failed: %v", err)
	}
	if st.TargetMonths != 0 || st.TargetMinor != 0 || !st.HasRunway || st.RunwayMonths != 2 || st.RunwayTenths != 25 || st.HasCoverage {
		t.Fatalf("unexpected negative-months status: %+v", st)
	}

	// Negative reserves: runway is 0, coverage is 0%, shortfall covers both deficit and target.
	st, err = Evaluate(Basis{FixedMonthlyMinor: 100000, Currency: "USD"}, -25000, 3)
	if err != nil {
		t.Fatalf("negative reserves failed: %v", err)
	}
	if st.TargetMinor != 300000 || st.ShortfallMinor != 325000 || !st.HasRunway || st.RunwayMonths != 0 ||
		st.RunwayTenths != 0 || !st.HasCoverage || st.CoveragePct != 0 {
		t.Fatalf("unexpected negative-reserves status: %+v", st)
	}

	// Overflow checks across every derived field.
	for name, run := range map[string]func() error{
		"essential sum overflow": func() error {
			_, err := Evaluate(Basis{FixedMonthlyMinor: math.MaxInt64, EssentialSpendMonthlyMinor: 1}, 0, 3)
			return err
		},
		"target mul overflow": func() error {
			_, err := Evaluate(Basis{FixedMonthlyMinor: math.MaxInt64 / 2}, 0, 3)
			return err
		},
		"shortfall sub overflow": func() error {
			_, err := Evaluate(Basis{FixedMonthlyMinor: 100}, math.MinInt64, 3)
			return err
		},
		"runway tenths overflow": func() error {
			_, err := Evaluate(Basis{FixedMonthlyMinor: 1}, math.MaxInt64, 1)
			return err
		},
		"coverage pct overflow": func() error {
			_, err := Evaluate(Basis{FixedMonthlyMinor: 1}, math.MaxInt64/10, 1)
			return err
		},
	} {
		if err := run(); !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%s: got err=%v, want money.ErrOverflow", name, err)
		}
	}
}
