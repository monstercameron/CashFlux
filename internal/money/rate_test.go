// SPDX-License-Identifier: MIT

package money

import (
	"errors"
	"math"
	"math/big"
	"testing"
)

func rateOf(t *testing.T, v float64) Rate {
	t.Helper()
	r, err := RateOf(v)
	if err != nil {
		t.Fatalf("RateOf(%v): %v", v, err)
	}
	return r
}

func TestRateReadsTheDecimalNumber(t *testing.T) {
	for v, want := range map[float64]string{
		0: "0", 1: "1", 1.005: "1.005", -0.85: "-0.85", 19.99: "19.99", 1e-7: "0.0000001",
		1.5e21: "1500000000000000000000", 0.30000000000000004: "0.30000000000000004",
		math.SmallestNonzeroFloat64: "5e-324", math.MaxFloat64: "1.7976931348623157e308",
	} {
		r := rateOf(t, v)
		got := new(big.Rat)
		if r.num != nil {
			got.SetFrac(r.num, r.den)
		}
		if exact, _ := new(big.Rat).SetString(want); got.Cmp(exact) != 0 {
			t.Errorf("RateOf(%v) = %v, want %s", v, got, want)
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := RateOf(v); !errors.Is(err, ErrInvalidRate) {
			t.Errorf("RateOf(%v): got %v, want ErrInvalidRate", v, err)
		}
	}
}

func TestRateOfAmount(t *testing.T) {
	tests := []struct {
		amount int64
		rate   float64
		want   int64
	}{
		{100, 1.005, 101}, {-100, 1.005, -101}, {300, 1.005, 302}, {100, 0, 0}, {0, 5, 0},
		{math.MaxInt64, 1, math.MaxInt64}, {math.MinInt64, 1, math.MinInt64}, {3, 0.5, 2}, {1, 0.49, 0},
	}
	for _, test := range tests {
		got, err := rateOf(t, test.rate).Of(test.amount, RoundHalfAwayFromZero)
		if err != nil || got != test.want {
			t.Errorf("%d × %v = %d, %v; want %d", test.amount, test.rate, got, err, test.want)
		}
	}
	if _, err := rateOf(t, 1.01).Of(math.MaxInt64, RoundHalfAwayFromZero); !errors.Is(err, ErrOverflow) {
		t.Errorf("got %v, want ErrOverflow", err)
	}
	if got, err := (Rate{}).Of(5, RoundHalfAwayFromZero); got != 0 || err != nil {
		t.Errorf("the zero rate: %d, %v", got, err)
	}
	if _, err := rateOf(t, 1).Of(1, 0); !errors.Is(err, ErrRoundingMode) {
		t.Errorf("got %v, want ErrRoundingMode", err)
	}
}

func TestRateArithmeticIsExact(t *testing.T) {
	yearly := rateOf(t, 19.99)
	divisor, err := NewRate(1200, 1)
	if err != nil {
		t.Fatal(err)
	}
	monthly, err := yearly.Div(divisor)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := monthly.Of(1_200_000, RoundHalfAwayFromZero); got != 19990 || err != nil {
		t.Errorf("a month's interest: %d, %v; want 19990", got, err)
	}
	if got, err := monthly.Mul(divisor).Of(100, RoundHalfAwayFromZero); got != 1999 || err != nil {
		t.Errorf("dividing and multiplying back: %d, %v", got, err)
	}
	negative, err := NewRate(1, -2)
	if err != nil || negative.Sign() != -1 {
		t.Fatalf("1/-2: sign %d, %v", negative.Sign(), err)
	}
	back, err := negative.Div(negative)
	if err != nil || back.Sign() != 1 {
		t.Errorf("a rate divided by itself: sign %d, %v", back.Sign(), err)
	}
	if _, err := NewRate(1, 0); !errors.Is(err, ErrDivisionByZero) {
		t.Errorf("got %v, want ErrDivisionByZero", err)
	}
	if _, err := yearly.Div(Rate{}); !errors.Is(err, ErrDivisionByZero) {
		t.Errorf("got %v, want ErrDivisionByZero", err)
	}
	if zero, err := (Rate{}).Div(yearly); err != nil || zero.Sign() != 0 || yearly.Mul(Rate{}).Sign() != 0 {
		t.Errorf("zero is not absorbed: %v", err)
	}
}

func TestRateSumsAndPowers(t *testing.T) {
	percent := func(v float64) Rate {
		r, err := Percent(v)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	of := func(r Rate, amount int64) int64 {
		got, err := r.Of(amount, RoundHalfAwayFromZero)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := of(percent(4.35), 100); got != 4 {
		t.Errorf("4.35%% of 1.00 = %d, want 4", got)
	}
	// 0.1 and 0.2 add up to 0.3 here, which they do not in binary.
	if got := of(percent(0.1).Add(percent(0.2)), 500_000); got != 1500 {
		t.Errorf("0.1%% + 0.2%% of 5,000.00 = %d, want 1500", got)
	}
	if got := of(Rate{}.Add(percent(5)).Add(Rate{}).Add(percent(-5)), 100); got != 0 {
		t.Errorf("5%% - 5%% = %d, want 0", got)
	}
	growth, err := Growth(7)
	if err != nil {
		t.Fatal(err)
	}
	ten, err := growth.Pow(10)
	if err != nil {
		t.Fatal(err)
	}
	if got := of(ten, 1_000_000); got != 1_967_151 { // 1.07^10 = 1.967151357...
		t.Errorf("10,000.00 after ten years at 7%% = %d, want 1967151", got)
	}
	for _, r := range []Rate{{}, growth} {
		one, err := r.Pow(0)
		if err != nil || of(one, 123) != 123 {
			t.Errorf("a power of zero is not one: %v", err)
		}
		if _, err := r.Pow(-1); !errors.Is(err, ErrInvalidRate) {
			t.Errorf("a negative power: got %v, want ErrInvalidRate", err)
		}
	}
	if zero, err := (Rate{}).Pow(3); err != nil || zero.Sign() != 0 {
		t.Errorf("0 cubed = %v, %v", zero, err)
	}
	if nothing, err := Percent(0); err != nil || nothing.Sign() != 0 {
		t.Errorf("0%% = %v, %v", nothing, err)
	}
	for _, bad := range []func(float64) (Rate, error){Percent, Growth} {
		if _, err := bad(math.NaN()); !errors.Is(err, ErrInvalidRate) {
			t.Errorf("got %v, want ErrInvalidRate", err)
		}
	}
}

func TestRootRefusesWhatHasNone(t *testing.T) {
	loss, err := NewRate(-1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loss.Root(3); !errors.Is(err, ErrInvalidRate) {
		t.Errorf("the root of a negative rate: %v", err)
	}
	if _, err := (Rate{}).Root(0); !errors.Is(err, ErrInvalidRate) {
		t.Errorf("root 0: %v", err)
	}
	if zero, err := (Rate{}).Root(12); err != nil || zero.Sign() != 0 {
		t.Errorf("the root of 0 = %v, %v", zero, err)
	}
	tiny, err := RateOf(1e-300)
	if err != nil {
		t.Fatal(err)
	}
	if none, err := tiny.Root(2); err != nil || none.Sign() != 0 {
		t.Errorf("a root below the last decimal = %v, %v", none, err)
	}
}
