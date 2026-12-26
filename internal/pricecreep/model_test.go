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

// The vector file is written by formal/lean/generate/PriceCreep.lean using the
// definitions proved in formal/lean/CashFlux/PriceCreep.lean.
func TestMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "price-creep.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("only %d vector rows, want at least 1000", len(lines))
	}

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

	for rowIdx, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		parts := strings.Split(line, "\t")
		if len(parts) != 15 {
			t.Fatalf("row %d: got %d columns, want 15: %q", rowIdx+1, len(parts), line)
		}

		previous := parseInt(parts[0])
		current := parseInt(parts[1])
		thresholdBps := parseInt(parts[2])
		fromPeriods := parseInt(parts[3])
		toPeriods := parseInt(parts[4])
		limit := parseInt(parts[5])
		spent := parseInt(parts[6])
		deltaMonthly := parseInt(parts[7])

		wantDelta := parseInt(parts[8])
		wantAlert := parseInt(parts[9]) != 0
		wantYearly := parseInt(parts[10])
		wantRaise := parseInt(parts[11])
		wantBeforePct := int(parseInt(parts[12]))
		wantAfterPct := int(parseInt(parts[13]))
		wantSuggested := parseInt(parts[14])

		gotDelta, err := pricecreep.Delta(previous, current)
		if err != nil {
			t.Fatalf("row %d (%s): Delta(%d, %d) unexpected error: %v", rowIdx+1, line, previous, current, err)
		}
		if gotDelta != wantDelta {
			t.Fatalf("row %d: Delta(%d, %d) = %d, want %d", rowIdx+1, previous, current, gotDelta, wantDelta)
		}
		if previous+gotDelta != current {
			t.Fatalf("row %d: delta conservation failed: %d + %d != %d", rowIdx+1, previous, gotDelta, current)
		}

		gotAlert := pricecreep.ExceedsThreshold(previous, current, thresholdBps)
		if gotAlert != wantAlert {
			t.Fatalf("row %d: ExceedsThreshold(%d, %d, %d) = %v, want %v",
				rowIdx+1, previous, current, thresholdBps, gotAlert, wantAlert)
		}

		gotYearly, err := pricecreep.YearlyDelta(gotDelta, fromPeriods)
		if err != nil {
			t.Fatalf("row %d: YearlyDelta(%d, %d) unexpected error: %v", rowIdx+1, gotDelta, fromPeriods, err)
		}
		if gotYearly != wantYearly {
			t.Fatalf("row %d: YearlyDelta(%d, %d) = %d, want %d", rowIdx+1, gotDelta, fromPeriods, gotYearly, wantYearly)
		}

		gotAnnual, err := pricecreep.AnnualImpact(previous, current, fromPeriods)
		if err != nil {
			t.Fatalf("row %d: AnnualImpact(%d, %d, %d) unexpected error: %v", rowIdx+1, previous, current, fromPeriods, err)
		}
		if gotAnnual != wantYearly {
			t.Fatalf("row %d: AnnualImpact(%d, %d, %d) = %d, want %d", rowIdx+1, previous, current, fromPeriods, gotAnnual, wantYearly)
		}

		cadence, ok := cadenceOf[fromPeriods]
		if !ok {
			t.Fatalf("row %d: unknown fromPeriods %d", rowIdx+1, fromPeriods)
		}
		period, ok := periodOf[toPeriods]
		if !ok {
			t.Fatalf("row %d: unknown toPeriods %d", rowIdx+1, toPeriods)
		}
		budget := domain.Budget{Period: period, Limit: money.New(1, "USD")}
		gotRaise, err := pricecreep.Raise(money.New(previous, "USD"), money.New(current, "USD"), cadence, budget, rates)
		if err != nil {
			t.Fatalf("row %d: Raise(%d, %d, %s -> %s) unexpected error: %v", rowIdx+1, previous, current, cadence, period, err)
		}
		if gotRaise.Amount != wantRaise {
			t.Fatalf("row %d: Raise(%d, %d, %s -> %s) = %d, want %d", rowIdx+1, previous, current, cadence, period, gotRaise.Amount, wantRaise)
		}

		checked, err := pricecreep.PreviewChecked("Budget", "USD", limit, spent, deltaMonthly, true)
		if err != nil {
			t.Fatalf("row %d: PreviewChecked(%d, %d, %d) unexpected error: %v", rowIdx+1, limit, spent, deltaMonthly, err)
		}
		wantHasBudget := limit > 0
		if checked.HasBudget != wantHasBudget ||
			checked.BeforePct != wantBeforePct ||
			checked.AfterPct != wantAfterPct ||
			checked.SuggestedLimitMinor != wantSuggested {
			t.Fatalf("row %d: PreviewChecked(%d, %d, %d) = %+v, want hasBudget=%v before=%d after=%d suggested=%d",
				rowIdx+1, limit, spent, deltaMonthly, checked, wantHasBudget, wantBeforePct, wantAfterPct, wantSuggested)
		}

		preview := pricecreep.Preview("Budget", "USD", limit, spent, deltaMonthly, true)
		if preview != checked {
			t.Fatalf("row %d: Preview != PreviewChecked: %+v vs %+v", rowIdx+1, preview, checked)
		}
	}
}
