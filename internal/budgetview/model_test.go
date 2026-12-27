// SPDX-License-Identifier: MIT

package budgetview_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestFutureMonthAndBuildAnnualMatchTheProvedModel checks budgetview.BuildAnnual and
// budgetview.FutureMonth against formal/lean/CashFlux/BudgetMoves.lean via
// budget-moves-annual.tsv (kind 1), including shared-category deduplication and saving isolation.
func TestFutureMonthAndBuildAnnualMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-annual.tsv")
	checked := 0
	for idx, line := range lines {
		v := parseModelInts(t, idx+1, line)
		if v[0] != 1 {
			continue
		}
		checked++
		gridYear, nowYear, nowMonth := int(v[1]), int(v[2]), time.Month(v[3]+1)
		lim0, lim1, savLim := v[4], v[5], v[6]
		sharedSpend, onlySpend0 := v[7], v[8]
		wantPlan, wantActual, wantFM := v[9], v[10], int(v[11])

		now := time.Date(nowYear, nowMonth, 15, 0, 0, 0, 0, time.UTC)
		cats := []domain.Category{
			{ID: "shared", Name: "Shared", Kind: domain.KindExpense},
			{ID: "only0", Name: "Only0", Kind: domain.KindExpense},
			{ID: "sav", Name: "Sav", Kind: domain.KindExpense},
		}
		bs := []domain.Budget{
			{ID: "b0", Name: "B0", CategoryID: "shared", CategoryIDs: []string{"shared", "only0"}, Period: domain.PeriodMonthly, Limit: money.New(lim0, "USD")},
			{ID: "b1", Name: "B1", CategoryID: "shared", Period: domain.PeriodMonthly, Limit: money.New(lim1, "USD")},
			{ID: "bsav", Name: "Sav", CategoryID: "sav", Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: money.New(savLim, "USD")},
		}
		var txns []domain.Transaction
		if sharedSpend > 0 {
			txns = append(txns, domain.Transaction{ID: "t-sh", AccountID: "chk", CategoryID: "shared", Date: time.Date(gridYear, 2, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-sharedSpend, "USD")})
		}
		if onlySpend0 > 0 {
			txns = append(txns, domain.Transaction{ID: "t-o0", AccountID: "chk", CategoryID: "only0", Date: time.Date(gridYear, 2, 11, 0, 0, 0, 0, time.UTC), Amount: money.New(-onlySpend0, "USD")})
		}
		res := budgetview.BuildAnnual(bs, budgeting.NewNettedLedger(txns, nil), cats, gridYear, currency.Rates{Base: "USD"}, time.Sunday, now)
		if res.Err != nil {
			t.Fatalf("row %d: BuildAnnual err: %v", idx+1, res.Err)
		}
		if got := budgetview.FutureMonth(res.Grid, now); got != wantFM {
			t.Fatalf("row %d: FutureMonth = %d, want %d", idx+1, got, wantFM)
		}
		if res.Grid.GrandPlan.Amount != wantPlan || res.Grid.GrandActual.Amount != wantActual {
			t.Fatalf("row %d: GrandPlan=%d GrandActual=%d, want %d, %d",
				idx+1, res.Grid.GrandPlan.Amount, res.Grid.GrandActual.Amount, wantPlan, wantActual)
		}
	}
	if checked < 4 {
		t.Fatalf("checked only %d budgetview annual vectors, want >= 4", checked)
	}
}

func parseModelInts(t *testing.T, row int, line string) []int64 {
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
