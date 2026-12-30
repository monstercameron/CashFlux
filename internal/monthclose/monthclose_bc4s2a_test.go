// SPDX-License-Identifier: MIT

package monthclose

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestCarryTargetsHonorsBiweeklyPayAnchor(t *testing.T) {
	payday := time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)
	ref := time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)
	source, target := CarryTargetsAnchored(domain.Budget{Period: domain.PeriodBiweekly}, ref, time.Monday, payday)
	if want := time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC); !source.Equal(want) {
		t.Fatalf("source = %s, want %s", source.Format(time.DateOnly), want.Format(time.DateOnly))
	}
	if want := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC); !target.Equal(want) {
		t.Fatalf("target = %s, want %s", target.Format(time.DateOnly), want.Format(time.DateOnly))
	}
}
