// SPDX-License-Identifier: MIT

package reports_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

func TestWhatAnEstimateSaysOfTheYear(t *testing.T) {
	for passed, want := range map[int]bool{0: false, 1: true, 364: true, 365: false} {
		if got := (reports.Estimate{DaysPassed: passed, DaysInYear: 365}).Scaled(); got != want {
			t.Errorf("after %d days: carried on %v", passed, got)
		}
	}
	for payment, want := range map[int]bool{0: false, 1: true, 3: true, 4: false} {
		if got := (reports.Estimate{Payment: payment}).PartDue(); got != want {
			t.Errorf("payment %d: a part is due %v", payment, got)
		}
	}
}
