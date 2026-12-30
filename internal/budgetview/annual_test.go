package budgetview

import (
	"errors"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"math"
	"testing"
	"time"
)

func TestAnnualBuildAndProjection(t *testing.T) {
	now := day(2026, 10, 19)
	b := budget("b", 1200)
	cats := []domain.Category{{ID: "c", Name: "Food", Kind: domain.KindExpense}}
	build := BuildAnnual([]domain.Budget{b}, nil, cats, 2026, usd(), time.Monday, now)
	if build.Err != nil || build.Grid.GrandPlan.Amount != 14400 || !build.Covers["b"]["c"] {
		t.Fatal(build)
	}
	rec := domain.Recurring{ID: "r", CategoryID: "c", Amount: money.New(-100, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(2026, 11, 1)}
	projection := ProjectAnnual(build.Grid, []domain.Budget{b}, nil, build.Covers, []domain.Recurring{rec}, nil, now, usd())
	if projection.Err != nil || projection.FromMonth != 10 || projection.PerBudget["b"][10] != 100 || projection.Totals[10] != 100 || projection.Totals[9] != 0 {
		t.Fatal(projection)
	}
	// Overlapping rows retain their individual projection, but totals count it once.
	grid := build.Grid
	copyRow := grid.Rows[0]
	copyRow.BudgetID = "other"
	both := []domain.Budget{b, budget("other", 1200)}
	grid.Rows = append(grid.Rows, copyRow)
	covers := map[string]map[string]bool{"b": {"c": true}, "other": {"c": true}}
	projection = ProjectAnnual(grid, both, nil, covers, []domain.Recurring{rec}, nil, now, usd())
	if projection.Err != nil || projection.Totals[10] != 100 || projection.PerBudget["other"][10] != 100 {
		t.Fatal(projection)
	}
	rec.Amount = money.New(math.MinInt64, "USD")
	if got := ProjectAnnual(grid, both, nil, covers, []domain.Recurring{rec}, nil, now, usd()); got.Err == nil {
		t.Fatal("projection overflow")
	}
	for _, year := range []int{2025, 2026, 2027} {
		month := CurrentMonth(now, year)
		wantMonth, wantFuture := -1, 12
		if year == 2026 {
			wantMonth, wantFuture = 9, 10
		}
		if year == 2027 {
			wantFuture = 0
		}
		if month != wantMonth || FutureMonth(budgeting.AnnualGrid{Year: year, CurrentMonth: month}, now) != wantFuture {
			t.Fatal(year)
		}
	}
}

func TestAnnualMixedCurrenciesAndFailures(t *testing.T) {
	now := day(2026, 10, 19)
	euro := budget("eur", 100)
	euro.Limit.Currency = "EUR"
	for _, tc := range []struct {
		name             string
		budgets          []domain.Budget
		rates            currency.Rates
		total            int64
		rowErr, buildErr bool
	}{
		{"empty", nil, usd(), 0, false, false},
		{"zero", []domain.Budget{budget("zero", 0)}, usd(), 0, false, false},
		{"mixed", []domain.Budget{budget("usd", 100), euro}, currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": .5})}, 1800, false, false},
		{"missing FX", []domain.Budget{euro}, usd(), 0, true, false},
		{"row overflow", []domain.Budget{budget("huge", math.MaxInt64)}, usd(), 0, true, false},
		{"total overflow", []domain.Budget{budget("first", math.MaxInt64/16), budget("second", math.MaxInt64/16)}, usd(), 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildAnnual(tc.budgets, nil, nil, 2026, tc.rates, time.Monday, now)
			if (got.Err != nil) != tc.buildErr {
				t.Fatal(got.Err)
			}
			if tc.buildErr {
				return
			}
			if got.Grid.GrandPlan.Amount != tc.total {
				t.Fatal(got.Grid.GrandPlan)
			}
			if len(got.Grid.Rows) > 0 && (got.Grid.Rows[0].Error != nil) != tc.rowErr {
				t.Fatal(got.Grid.Rows)
			}
		})
	}
	grid := budgeting.AnnualGrid{Year: 2027, CurrentMonth: -1, Currency: "USD", Rows: []budgeting.AnnualGridRow{{BudgetID: "a"}, {BudgetID: "b"}}}
	covers := map[string]map[string]bool{"a": {"a": true}, "b": {"b": true}}
	both := []domain.Budget{{ID: "a", CategoryID: "a"}, {ID: "b", CategoryID: "b"}}
	recs := []domain.Recurring{}
	for _, id := range []string{"a", "b"} {
		recs = append(recs, domain.Recurring{ID: id, CategoryID: id, Amount: money.New(-math.MaxInt64/2-1, "USD"), Cadence: domain.CadenceYearly, NextDue: day(2027, 1, 1)})
	}
	if got := ProjectAnnual(grid, both, nil, covers, recs, nil, now, usd()); !errors.Is(got.Err, money.ErrOverflow) {
		t.Fatal(got)
	}
	recs[0].Amount = money.New(-100, "EUR")
	if got := ProjectAnnual(grid, both, nil, covers, recs[:1], nil, now, usd()); got.Err != nil || got.Totals[0] != 0 {
		t.Fatal(got)
	}
}

func TestSummarizeAnnual(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		got := SummarizeAnnual(budgeting.AnnualGrid{Currency: "USD"}, 10)
		if got.UsedPct != 0 || got.OverCellCount != 0 || got.OverRowCount != 0 || got.RowCount != 0 || got.OverPlan {
			t.Fatalf("empty=%+v", got)
		}
	})
	t.Run("counts past and current over cells and ignores future and error rows", func(t *testing.T) {
		r1 := budgeting.AnnualGridRow{BudgetID: "a"}
		r1.Cells[0].Over = true  // Jan (past)
		r1.Cells[9].Over = true  // Oct (current, < fromMonth=10)
		r1.Cells[10].Over = true // Nov (future, >= fromMonth=10) -> ignored
		r2 := budgeting.AnnualGridRow{BudgetID: "b"}
		r2.Cells[5].Over = true // Jun (past)
		rErr := budgeting.AnnualGridRow{BudgetID: "err", Error: errors.New("fx")}
		rErr.Cells[0].Over = true // skipped due to Error
		grid := budgeting.AnnualGrid{
			Currency:    "USD",
			GrandPlan:   money.New(100000, "USD"),
			GrandActual: money.New(75000, "USD"),
			Rows:        []budgeting.AnnualGridRow{r1, r2, rErr},
		}
		got := SummarizeAnnual(grid, 10)
		if got.UsedPct != 75 || got.RemainingTotal.Amount != 25000 || got.OverPlan || got.RowCount != 2 || got.OverCellCount != 3 || got.OverMonthCount != 3 || got.OverRowCount != 2 {
			t.Fatalf("got=%+v", got)
		}
	})
	t.Run("distinct over-budget months (#258)", func(t *testing.T) {
		r1 := budgeting.AnnualGridRow{BudgetID: "a"}
		r1.Cells[2].Over = true
		r2 := budgeting.AnnualGridRow{BudgetID: "b"}
		r2.Cells[2].Over = true
		grid := budgeting.AnnualGrid{
			Currency: "USD",
			Rows:     []budgeting.AnnualGridRow{r1, r2},
		}
		got := SummarizeAnnual(grid, 12)
		if got.OverCellCount != 2 || got.OverMonthCount != 1 || got.OverRowCount != 2 {
			t.Fatalf("got=%+v, want OverCellCount=2 OverMonthCount=1 OverRowCount=2", got)
		}
	})
	t.Run("over annual plan", func(t *testing.T) {
		grid := budgeting.AnnualGrid{
			Currency:    "USD",
			GrandPlan:   money.New(50000, "USD"),
			GrandActual: money.New(60000, "USD"),
		}
		got := SummarizeAnnual(grid, 12)
		if !got.OverPlan || got.UsedPct != 120 || got.RemainingTotal.Amount != -10000 {
			t.Fatalf("got=%+v", got)
		}
	})
}
