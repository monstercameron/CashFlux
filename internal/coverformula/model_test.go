// SPDX-License-Identifier: MIT

package coverformula_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/coverformula"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestCoverFormulaMatchesTheProvedModel checks coverformula.Context.AmountMinor and Weight
// against the Lean model in formal/lean/CashFlux/BudgetMoves.lean via
// budget-moves-explain.tsv (kind 5), covering 0-, 2-, and 3-decimal currencies and clamping.
func TestCoverFormulaMatchesTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-explain.tsv")
	checked := 0
	now := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	for idx, line := range lines {
		v := parseInts(t, idx+1, line)
		if v[0] != 5 {
			continue
		}
		checked++
		num, den, scale, wantAmt, wantWeight := v[1], v[2], v[3], v[4], v[5]
		cur := currencyForScale(t, scale)
		ctx := coverformula.Context{
			Txns:  budgeting.NewNettedLedger([]domain.Transaction(nil), nil),
			Rates: currency.Rates{Base: cur},
			Now:   now,
		}
		b := domain.Budget{
			ID: "b1", Name: "B1", CategoryID: "c1", Period: domain.PeriodMonthly,
			Limit: money.New(10000, cur),
		}
		expr := fmt.Sprintf("(%d) / (%d)", num, den)
		gotAmt, err := ctx.AmountMinor(expr, b)
		if err != nil {
			t.Fatalf("row %d: AmountMinor(%q) err: %v", idx+1, expr, err)
		}
		if gotAmt != wantAmt {
			t.Fatalf("row %d: AmountMinor(%q, %s) = %d, want %d", idx+1, expr, cur, gotAmt, wantAmt)
		}
		gotW, err := ctx.Weight(expr, b)
		if err != nil {
			t.Fatalf("row %d: Weight(%q) err: %v", idx+1, expr, err)
		}
		if int64(gotW) != wantWeight {
			t.Fatalf("row %d: Weight(%q) = %d, want %d", idx+1, expr, gotW, wantWeight)
		}
	}
	if checked < 6 {
		t.Fatalf("checked only %d coverformula vectors, want >= 6", checked)
	}
}

func currencyForScale(t *testing.T, scale int64) string {
	t.Helper()
	switch scale {
	case 1:
		return "JPY"
	case 100:
		return "USD"
	case 1000:
		return "KWD"
	default:
		t.Fatalf("unsupported scale %d", scale)
		return ""
	}
}

func parseInts(t *testing.T, row int, line string) []int64 {
	t.Helper()
	fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
	out := make([]int64, len(fields))
	for i, f := range fields {
		n, err := strconv.ParseInt(f, 10, 64)
		if err != nil {
			t.Fatalf("row %d field %d (%q): %v", row, i, f, err)
		}
		out[i] = n
	}
	return out
}
