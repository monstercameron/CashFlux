// SPDX-License-Identifier: MIT

package budgetplan

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestBudgetPlanMatchesTheProvedModel compares ScaleMonthlyIncome, Project
// (including goalMonthsSchedule and splitGoalMonths), PerBudget, and TotalUnique
// against formal/lean/CashFlux/Projections.lean via formal/lean/vectors/projections.tsv
// (kinds 2 and 3).
func TestBudgetPlanMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "projections.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	checkedScale, checkedPlan := 0, 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 16 {
			t.Fatalf("projections.tsv line has %d fields, want 16", len(fields))
		}
		if fields[0] != "2" && fields[0] != "3" {
			continue
		}
		v := make([]int64, 16)
		for j, s := range fields {
			v[j], err = strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
		}

		switch fields[0] {
		case "2":
			monthly := money.New(v[1], "USD")
			year := int(v[2])
			start := time.Date(year, time.Month(v[3]), int(v[4]), 0, 0, 0, 0, time.UTC)
			end := time.Date(year, time.Month(v[5]), int(v[6]), 0, 0, 0, 0, time.UTC)
			want := v[7]

			got, err := ScaleMonthlyIncome(monthly, start, end)
			if err != nil {
				t.Fatalf("ScaleMonthlyIncome(%d, %s..%s): %v", v[1], start.Format("2006-01-02"), end.Format("2006-01-02"), err)
			}
			if got.Amount != want {
				t.Fatalf("ScaleMonthlyIncome(%d, %s..%s) = %d, want %d",
					v[1], start.Format("2006-01-02"), end.Format("2006-01-02"), got.Amount, want)
			}
			checkedScale++

		case "3":
			fromMonth := int(v[1])
			rec0, rec1 := v[2], v[3]
			goalPart, goalLacks, sharedPart := v[4], v[5], v[6]
			overlap := v[7] == 1
			wantB1Year, wantB2Year, wantUniqueYear := v[8], v[9], v[10]
			wantB1First, wantB2First, wantUniqueFirst := v[11], v[12], v[13]
			wantGoalSum := v[14]

			jan1 := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
			var recs []domain.Recurring
			if rec0 > 0 {
				recs = append(recs, domain.Recurring{
					ID: "r0", Amount: usd(-rec0), Cadence: domain.CadenceMonthly,
					NextDue: jan1, CategoryID: "c0",
				})
			}
			if rec1 > 0 {
				recs = append(recs, domain.Recurring{
					ID: "r1", Amount: usd(-rec1), Cadence: domain.CadenceMonthly,
					NextDue: jan1, CategoryID: "c1",
				})
			}

			gs := []domain.Goal{
				{
					ID:                  "g-cat",
					CategoryID:          "c0",
					TargetAmount:        usd(goalLacks),
					MonthlyContribution: usd(goalPart),
				},
			}
			if goalLacks == 0 {
				// A goal without a target is no goal; one that lacks nothing has all of it.
				gs[0].TargetAmount = usd(100)
				gs[0].CurrentAmount = usd(100)
			}
			if sharedPart > 0 {
				gs = append(gs, domain.Goal{
					ID:                  "g-shared",
					BudgetIDs:           []string{"b2", "b1"},
					TargetAmount:        usd(12 * sharedPart), // never reached before the year ends
					MonthlyContribution: usd(sharedPart),
				})
			}

			p := projected(t, recs, gs, 2026, fromMonth, usdRates)
			if p.Error != nil {
				t.Fatalf("Project error: %v", p.Error)
			}
			// Earlier months must be zero.
			for m := 0; m < fromMonth; m++ {
				if p.Recurring["c0"][m] != 0 || p.Recurring["c1"][m] != 0 ||
					p.GoalsByCategory["c0"][m] != 0 || p.GoalsByBudget["b1"][m] != 0 || p.GoalsByBudget["b2"][m] != 0 {
					t.Fatalf("fromMonth=%d had non-zero projection in month %d", fromMonth, m)
				}
			}
			if gotGoalSum := sumMonths(p.GoalsByCategory["c0"]); gotGoalSum != wantGoalSum {
				t.Fatalf("fromMonth=%d goalPart=%d lacks=%d: goal sum = %d, want %d",
					fromMonth, goalPart, goalLacks, gotGoalSum, wantGoalSum)
			}

			covers := map[string]map[string]bool{
				"b1": {"c0": true},
				"b2": {"c1": true},
			}
			if overlap {
				covers["b1"]["c1"] = true
			}
			per, err := p.PerBudget([]string{"b1", "b2"}, covers)
			if err != nil {
				t.Fatalf("PerBudget: %v", err)
			}
			uniq, err := p.TotalUnique([]string{"b1", "b2"}, covers)
			if err != nil {
				t.Fatalf("TotalUnique: %v", err)
			}
			if sumMonths(per["b1"]) != wantB1Year || sumMonths(per["b2"]) != wantB2Year || sumMonths(uniq) != wantUniqueYear {
				t.Fatalf("year totals (b1=%d b2=%d uniq=%d), want (%d %d %d)",
					sumMonths(per["b1"]), sumMonths(per["b2"]), sumMonths(uniq),
					wantB1Year, wantB2Year, wantUniqueYear)
			}
			if per["b1"][fromMonth] != wantB1First || per["b2"][fromMonth] != wantB2First || uniq[fromMonth] != wantUniqueFirst {
				t.Fatalf("month %d (b1=%d b2=%d uniq=%d), want (%d %d %d)",
					fromMonth, per["b1"][fromMonth], per["b2"][fromMonth], uniq[fromMonth],
					wantB1First, wantB2First, wantUniqueFirst)
			}
			checkedPlan++
		}
	}
	if checkedScale < 250 || checkedPlan < 250 {
		t.Fatalf("checked scale=%d plan=%d, want >= 250 each", checkedScale, checkedPlan)
	}
}
