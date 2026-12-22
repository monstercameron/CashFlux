// SPDX-License-Identifier: MIT

package debtplan

import (
	"testing"
	"time"
)

var start = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

func TestBiweeklySavesTimeAndInterest(t *testing.T) {
	// A 30-year $300,000 mortgage at 6%.
	b, ok := SimulateBiweekly(30_000_000, 6, 360, start)
	if !ok {
		t.Fatal("expected a comparison")
	}
	if b.BiweeklyMonths >= b.MonthlyMonths {
		t.Errorf("biweekly took %d months against monthly's %d — it must be shorter",
			b.BiweeklyMonths, b.MonthlyMonths)
	}
	if b.InterestSavedMinor <= 0 {
		t.Errorf("interest saved = %d, want a positive saving", b.InterestSavedMinor)
	}
	if b.MonthsSaved != b.MonthlyMonths-b.BiweeklyMonths {
		t.Errorf("months saved = %d, want %d", b.MonthsSaved, b.MonthlyMonths-b.BiweeklyMonths)
	}
}

func TestTheExtraPaymentIsReportedBecauseItIsTheMechanism(t *testing.T) {
	// The whole effect is a thirteenth payment a year. Somebody who cannot afford
	// one cannot afford this plan, and hiding the cost makes it look free.
	b, ok := SimulateBiweekly(30_000_000, 6, 360, start)
	if !ok {
		t.Fatal("expected a comparison")
	}
	if b.ExtraPerYearMinor <= 0 {
		t.Error("the extra annual cost must be stated")
	}
	// It is one whole monthly payment, and each fortnightly payment is half of one.
	if b.HalfPaymentMinor*2 < b.ExtraPerYearMinor-2 || b.HalfPaymentMinor*2 > b.ExtraPerYearMinor+2 {
		t.Errorf("half payment %d doubled should be the monthly payment %d",
			b.HalfPaymentMinor, b.ExtraPerYearMinor)
	}
}

func TestBiweeklyRefusesWhatCannotBeModelled(t *testing.T) {
	cases := []struct {
		name    string
		balance int64
		apr     float64
		term    int
	}{
		{"no balance", 0, 6, 360},
		{"no term", 30_000_000, 6, 0},
		{"negative rate", 30_000_000, -1, 360},
	}
	for _, c := range cases {
		if _, ok := SimulateBiweekly(c.balance, c.apr, c.term, start); ok {
			t.Errorf("%s: expected a refusal", c.name)
		}
	}
}

func TestZeroInterestStillShortensTheTerm(t *testing.T) {
	// Nothing is saved in interest, but the loan still ends sooner — and
	// reporting no benefit at all would be wrong.
	b, ok := SimulateBiweekly(1_200_000, 0, 24, start)
	if !ok {
		t.Fatal("expected a comparison")
	}
	if b.InterestSavedMinor != 0 {
		t.Errorf("interest saved = %d, want 0 at 0%% APR", b.InterestSavedMinor)
	}
	if b.MonthsSaved <= 0 {
		t.Error("paying more each year must still finish sooner")
	}
}
