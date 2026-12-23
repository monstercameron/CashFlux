// SPDX-License-Identifier: MIT

package budgetview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestFormatImpactPeriodNamesEveryQuarter(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	quarters := []string{"Q1 2026", "Q2 2026", "Q3 2026", "Q4 2026"}
	for month := time.January; month <= time.December; month++ {
		start := time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC)
		if got, want := formatImpactPeriod(domain.PeriodQuarterly, start, now), quarters[(month-1)/3]; got != want {
			t.Errorf("%s: got %q, want %q", month, got, want)
		}
	}
}
