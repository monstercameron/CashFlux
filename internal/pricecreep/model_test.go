// SPDX-License-Identifier: MIT

package pricecreep_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/pricecreep"
)

// TestMatchesTheProvedModel verifies pricecreep.Raise against every kind-0 row emitted
// by formal/lean/generate/PriceCreep.lean (CashFlux.PriceCreep.periodRaise).
func TestMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "price-creep.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")

	cadenceOf := map[int64]domain.RecurringCadence{
		52: domain.CadenceWeekly,
		26: domain.CadenceBiweekly,
		24: domain.CadenceSemimonthly,
		12: domain.CadenceMonthly,
		4:  domain.CadenceQuarterly,
		1:  domain.CadenceYearly,
	}
	periodOf := map[int64]domain.Period{
		52: domain.PeriodWeekly,
		26: domain.PeriodBiweekly,
		24: domain.PeriodSemimonthly,
		12: domain.PeriodMonthly,
		4:  domain.PeriodQuarterly,
		1:  domain.PeriodYearly,
	}
	rates := currency.Rates{Base: "USD"}

	parseInt := func(s string) int64 {
		t.Helper()
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return n
	}

	checked := 0
	for rowIdx, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		parts := strings.Split(line, "\t")
		if parts[0] != "0" {
			continue
		}
		if len(parts) != 6 {
			t.Fatalf("row %d: got %d columns, want 6: %q", rowIdx+1, len(parts), line)
		}
		previous, current := parseInt(parts[1]), parseInt(parts[2])
		fromPeriods, toPeriods := parseInt(parts[3]), parseInt(parts[4])
		wantRaise := parseInt(parts[5])

		budget := domain.Budget{Period: periodOf[toPeriods], Limit: money.New(1, "USD")}
		gotRaise, err := pricecreep.Raise(money.New(previous, "USD"), money.New(current, "USD"), cadenceOf[fromPeriods], budget, rates)
		if err != nil {
			t.Fatalf("row %d: Raise(%d, %d, %d -> %d): %v", rowIdx+1, previous, current, fromPeriods, toPeriods, err)
		}
		if gotRaise.Amount != wantRaise {
			t.Fatalf("row %d: Raise(%d, %d, %d -> %d) = %d, want %d",
				rowIdx+1, previous, current, fromPeriods, toPeriods, gotRaise.Amount, wantRaise)
		}
		checked++
	}
	if checked < 250 {
		t.Fatalf("checked only %d Raise vectors, want >= 250", checked)
	}
}
