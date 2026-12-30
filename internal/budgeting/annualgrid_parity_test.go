// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// halfUp rounds a number that is not negative to a whole one.
func halfUp(x *big.Rat) int64 {
	twice := new(big.Int).Add(new(big.Int).Lsh(x.Num(), 1), x.Denom())
	return twice.Div(twice, new(big.Int).Lsh(x.Denom(), 1)).Int64()
}

func refBuildAnnualGrid(budgets []domain.Budget, all NettedLedger, year int, rates currency.Rates, covers map[string]map[string]bool) (AnnualGrid, error) {
	cur := rates.Base
	if cur == "" {
		cur = "USD"
	}
	grid := AnnualGrid{Year: year, Currency: cur, CurrentMonth: -1, GrandPlan: money.Zero(cur), GrandActual: money.Zero(cur)}
	for i := range 12 {
		grid.MonthPlanTotals[i] = money.Zero(cur)
		grid.MonthActualTotals[i] = money.Zero(cur)
	}
	for _, b := range budgets {
		row := AnnualGridRow{BudgetID: b.ID, Name: b.Name, Saving: b.IsSaving(), PlanTotal: money.Zero(cur), ActualTotal: money.Zero(cur)}
		cov, allYear := covers[b.ID], new(big.Rat)
		for m := range 12 {
			start := time.Date(year, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC)
			end := time.Date(year, time.Month(m+2), 1, 0, 0, 0, 0, time.UTC)
			baseLimit, err := BudgetBaseAt(b, start)
			if err != nil {
				row.Error = fmt.Errorf("budget %q limit for %s: %w", b.ID, start.Format("2006-01"), err)
				break
			}
			if baseLimit.Currency == "" {
				baseLimit.Currency = cur
			}
			perYear := map[domain.Period]int64{domain.PeriodMonthly: 12, domain.PeriodWeekly: 52, domain.PeriodQuarterly: 4, domain.PeriodYearly: 1}[b.Period]
			worth, known := rates.Rates[baseLimit.Currency]
			if baseLimit.Currency == cur {
				worth, known = currency.Quote(1), true
			}
			if !known {
				row.Error = fmt.Errorf("budget %q: %w", b.ID, currency.ErrUnknownRate)
				break
			}
			rate, ok := new(big.Rat).SetString(currency.QuoteText(worth))
			if !ok {
				return AnnualGrid{}, fmt.Errorf("no number: %s", currency.QuoteText(worth))
			}
			exact := new(big.Rat).Mul(rate, big.NewRat(baseLimit.Amount*perYear, 12))
			allYear.Add(allYear, exact)
			planBase := money.New(halfUp(exact), cur)
			spent := money.Zero(normalizedLimit(b, rates).Currency)
			for _, t := range all {
				if !dateutil.InRange(t.Date, start, end) {
					continue
				}
				t = WholeIn(t, rates, spent.Currency)
				amount, ok, cErr := ContributionChecked(b, t, func(id string) bool { return b.TracksCategory(id) || cov[id] })
				if cErr != nil {
					err = cErr
					break
				}
				if !ok {
					continue
				}
				conv, cErr := rates.Convert(amount, spent.Currency)
				if cErr != nil {
					err = cErr
					break
				}
				spent, err = spent.Add(conv)
				if err != nil {
					break
				}
			}
			if err != nil {
				row.Error = fmt.Errorf("budget %q actual for %s: %w", b.ID, start.Format("2006-01"), err)
				break
			}
			actualBase, err := rates.Convert(spent, cur)
			if err != nil {
				row.Error = fmt.Errorf("budget %q actual currency: %w", b.ID, err)
				break
			}
			row.Cells[m] = AnnualGridCell{Plan: planBase, Actual: actualBase, Over: !b.IsSaving() && actualBase.Amount > planBase.Amount}
			if row.ActualTotal, err = row.ActualTotal.Add(actualBase); err != nil {
				row.Error = err
				break
			}
		}
		row.PlanTotal.Amount = halfUp(allYear)
		if row.Error == nil && !b.IsSaving() {
			var err error
			if grid.GrandPlan, err = grid.GrandPlan.Add(row.PlanTotal); err != nil {
				return AnnualGrid{}, err
			}
			for m := range row.Cells {
				if grid.MonthPlanTotals[m], err = grid.MonthPlanTotals[m].Add(row.Cells[m].Plan); err != nil {
					return AnnualGrid{}, err
				}
			}
		}
		grid.Rows = append(grid.Rows, row)
	}
	var spendBudgets []domain.Budget
	for i, b := range budgets {
		if !b.IsSaving() && grid.Rows[i].Error == nil {
			spendBudgets = append(spendBudgets, b)
		}
	}
	union := PrepareSpendUnionWithCovers(spendBudgets, covers)
	for m := range 12 {
		start := time.Date(year, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(year, time.Month(m+2), 1, 0, 0, 0, 0, time.UTC)
		monthActual := money.Zero(cur)
		for _, txn := range all {
			if txn.Date.Before(start) || !txn.Date.Before(end) {
				continue
			}
			contrib, matched, _ := union.Contribution(WholeIn(txn, rates, cur))
			if !matched {
				continue
			}
			conv, err := rates.Convert(contrib, cur)
			if err != nil {
				return AnnualGrid{}, err
			}
			if monthActual, err = monthActual.Add(conv); err != nil {
				return AnnualGrid{}, err
			}
		}
		grid.MonthActualTotals[m] = monthActual
		var err error
		if grid.GrandActual, err = grid.GrandActual.Add(monthActual); err != nil {
			return AnnualGrid{}, err
		}
	}
	return grid, nil
}

func TestBuildAnnualGridBucketedParity(t *testing.T) {
	zones := []*time.Location{
		time.UTC,
		time.FixedZone("UTC-10", -10*3600),
		time.FixedZone("UTC-5", -5*3600),
		time.FixedZone("UTC+2", 2*3600),
		time.FixedZone("UTC+9", 9*3600),
		time.FixedZone("UTC+14", 14*3600),
	}
	currencies := []string{"USD", "EUR", "GBP", "CAD"} // CAD intentionally missing rate
	categories := []string{"food", "dining", "rent", "travel", "savings"}
	tags := []string{"trip", "home", ""}
	periods := []domain.Period{domain.PeriodMonthly, domain.PeriodWeekly, domain.PeriodQuarterly, domain.PeriodYearly}

	eurRate, err := money.NewRate(11, 10)
	if err != nil {
		t.Fatal(err)
	}
	gbpRate, err := money.NewRate(5, 4)
	if err != nil {
		t.Fatal(err)
	}
	rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{
		"EUR": eurRate,
		"GBP": gbpRate,
	}}

	rng := rand.New(rand.NewPCG(42, 99))
	const year = 2026
	covers := map[string]map[string]bool{
		"b0": {"dining": true},
	}

	for trial := range 250 {
		budgets := []domain.Budget{
			{ID: "b0", Name: "Food", CategoryID: "food", Period: periods[rng.IntN(len(periods))], Limit: money.New(int64(10000+rng.IntN(40000)), "USD")},
			{ID: "b1", Name: "Dining", CategoryID: "dining", Period: domain.PeriodMonthly, Limit: money.New(int64(5000+rng.IntN(15000)), "EUR")},
			{ID: "b2", Name: "Trip Tag", TrackedTags: []string{"trip"}, Period: domain.PeriodMonthly, Limit: money.New(int64(8000+rng.IntN(20000)), "GBP")},
			{ID: "b3", Name: "Save", CategoryID: "savings", Direction: domain.DirectionSave, Period: domain.PeriodMonthly, Limit: money.New(20000, "USD")},
		}
		if trial%5 == 0 {
			budgets = append(budgets, domain.Budget{
				ID: "b4", Name: "Missing FX", CategoryID: "travel", Period: domain.PeriodMonthly, Limit: money.New(15000, "CAD"),
			})
		}

		nTxns := rng.IntN(45)
		all := make(NettedLedger, nTxns)
		for i := range nTxns {
			y := year
			if rng.IntN(6) == 0 {
				y = year - 1 + rng.IntN(3)
			}
			month := time.Month(1 + rng.IntN(12))
			day := 1 + rng.IntN(28)
			if rng.IntN(3) == 0 {
				day = []int{1, 28, 30, 31}[rng.IntN(4)]
			}
			hour := []int{0, 1, 12, 22, 23}[rng.IntN(5)]
			loc := zones[rng.IntN(len(zones))]
			cur := currencies[rng.IntN(len(currencies))]
			amt := -int64(100 + rng.IntN(20000))
			cat := categories[rng.IntN(len(categories))]
			tx := domain.Transaction{
				ID:         fmt.Sprintf("t-%d-%d", trial, i),
				Date:       time.Date(y, month, day, hour, rng.IntN(60), 0, 0, loc),
				CategoryID: cat,
				Amount:     money.New(amt, cur),
			}
			if tag := tags[rng.IntN(len(tags))]; tag != "" {
				tx.Tags = []string{tag}
			}
			if cat == "savings" && rng.IntN(2) == 0 {
				tx.TransferAccountID = "acct-save"
			}
			all[i] = tx
		}

		got, err := BuildAnnualGrid(budgets, all, year, rates, time.Monday, time.Date(year+2, 6, 15, 0, 0, 0, 0, time.UTC), covers)
		want, wantErr := refBuildAnnualGrid(budgets, all, year, rates, covers)
		if (err != nil) != (wantErr != nil) {
			t.Fatalf("trial %d: err = %v, wantErr = %v", trial, err, wantErr)
		}
		if err != nil {
			continue
		}
		if got.GrandPlan != want.GrandPlan || got.GrandActual != want.GrandActual {
			t.Fatalf("trial %d: grand got=(%v,%v) want=(%v,%v)", trial, got.GrandPlan, got.GrandActual, want.GrandPlan, want.GrandActual)
		}
		if got.MonthPlanTotals != want.MonthPlanTotals || got.MonthActualTotals != want.MonthActualTotals {
			t.Fatalf("trial %d: month totals differ:\ngot:  plan=%v actual=%v\nwant: plan=%v actual=%v", trial, got.MonthPlanTotals, got.MonthActualTotals, want.MonthPlanTotals, want.MonthActualTotals)
		}
		if len(got.Rows) != len(want.Rows) {
			t.Fatalf("trial %d: rows=%d want=%d", trial, len(got.Rows), len(want.Rows))
		}
		for i := range got.Rows {
			gRow, wRow := got.Rows[i], want.Rows[i]
			if (gRow.Error != nil) != (wRow.Error != nil) {
				t.Fatalf("trial %d row %s: err=%v wantErr=%v", trial, gRow.BudgetID, gRow.Error, wRow.Error)
			}
			if gRow.Error != nil {
				continue
			}
			if !reflect.DeepEqual(gRow.Cells, wRow.Cells) || gRow.PlanTotal != wRow.PlanTotal || gRow.ActualTotal != wRow.ActualTotal {
				t.Fatalf("trial %d row %s differs:\ngot:  %+v\nwant: %+v", trial, gRow.BudgetID, gRow, wRow)
			}
		}
	}
}
