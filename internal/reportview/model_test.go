// SPDX-License-Identifier: MIT

package reportview

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/scope"
)

// The vectors come from formal/lean/generate/ReportView.lean, whose definitions
// are proved in formal/lean/CashFlux/ReportView.lean.
func TestReportViewMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "report-view.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("only %d vector lines", len(lines))
	}
	parseInt := func(s string) int64 {
		t.Helper()
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("parse int %q: %v", s, err)
		}
		return v
	}
	parseCSV := func(s string) []int64 {
		t.Helper()
		if s == "" {
			return nil
		}
		parts := strings.Split(s, ",")
		out := make([]int64, len(parts))
		for i, p := range parts {
			out[i] = parseInt(p)
		}
		return out
	}

	counts := map[string]int{}
	for idx, line := range lines {
		fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
		kind := fields[0]
		counts[kind]++
		switch kind {
		case "flow":
			if len(fields) != 9 {
				t.Fatalf("line %d: flow has %d fields, want 9", idx+1, len(fields))
			}
			incomes := parseCSV(fields[1])
			expenses := parseCSV(fields[2])
			wantInc := parseInt(fields[3])
			wantExp := parseInt(fields[4])
			wantNet := parseInt(fields[5])
			wantRates := parseCSV(fields[6])
			wantWholeRate := parseInt(fields[7])
			wantClamped := parseInt(fields[8])

			bounds := make([]time.Time, len(incomes)+1)
			var txns []domain.Transaction
			for i := range len(incomes) + 1 {
				bounds[i] = time.Date(2026, time.Month(1+i), 1, 0, 0, 0, 0, time.UTC)
			}
			for i := range incomes {
				if incomes[i] > 0 {
					txns = append(txns, domain.Transaction{
						ID:        fmt.Sprintf("inc-%d", i),
						AccountID: "chk",
						Date:      time.Date(2026, time.Month(1+i), 10, 0, 0, 0, 0, time.UTC),
						Amount:    money.New(incomes[i], "USD"),
					})
				}
				if expenses[i] > 0 {
					txns = append(txns, domain.Transaction{
						ID:        fmt.Sprintf("exp-%d", i),
						AccountID: "chk",
						Date:      time.Date(2026, time.Month(1+i), 15, 0, 0, 0, 0, time.UTC),
						Amount:    money.New(-expenses[i], "USD"),
					})
				}
			}
			accts := []domain.Account{{ID: "chk", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking}}
			got := BuildSeries(accts, txns, txns, scope.ReportScope{}, bounds, currency.Rates{Base: "USD"})
			if got.FlowError != nil {
				t.Fatalf("line %d: BuildSeries FlowError = %v", idx+1, got.FlowError)
			}
			if got.Flow.Income != wantInc || got.Flow.Expense != wantExp || got.Flow.Net() != wantNet {
				t.Fatalf("line %d: Flow = (%d, %d, net=%d), want (%d, %d, net=%d)",
					idx+1, got.Flow.Income, got.Flow.Expense, got.Flow.Net(), wantInc, wantExp, wantNet)
			}
			var sumBucketNet int64
			for i, f := range got.MonthFlows {
				sumBucketNet += f.Net()
				if int64(got.SavingsRates[i]) != wantRates[i] {
					t.Fatalf("line %d bucket %d: SavingsRate = %d, want %d", idx+1, i, got.SavingsRates[i], wantRates[i])
				}
			}
			if sumBucketNet != got.Flow.Net() {
				t.Fatalf("line %d: bucket net sum %d != Flow.Net() %d", idx+1, sumBucketNet, got.Flow.Net())
			}
			if gotRate := int64(got.Flow.SavingsRate()); gotRate != wantWholeRate {
				t.Fatalf("line %d: Flow.SavingsRate() = %d, want %d", idx+1, gotRate, wantWholeRate)
			}
			hero := BuildHeroSummary(healthscore.Result{Band: healthscore.BandGood, Score: 80}, got.Flow.SavingsRate())
			if int64(hero.KeptRateClamped) != wantClamped {
				t.Fatalf("line %d: KeptRateClamped = %d, want %d", idx+1, hero.KeptRateClamped, wantClamped)
			}

		case "category":
			if len(fields) != 10 {
				t.Fatalf("line %d: category has %d fields, want 10", idx+1, len(fields))
			}
			amounts := parseCSV(fields[1])
			totalExp := parseInt(fields[2])
			wantMax := parseInt(fields[3])
			wantTopCount := int(parseInt(fields[4]))
			wantRest := parseInt(fields[5])
			wantRestShare := parseInt(fields[6])
			wantRestWidth := parseInt(fields[7])
			wantShares := parseCSV(fields[8])
			wantWidths := parseCSV(fields[9])

			spending := make([]reports.CategorySpend, len(amounts))
			for i, a := range amounts {
				spending[i] = reports.CategorySpend{CategoryID: fmt.Sprintf("c%02d", i), Amount: a}
			}
			got, err := BuildCategoryReview(spending, nil, nil, false, 12, totalExp)
			if err != nil {
				t.Fatalf("line %d: BuildCategoryReview err = %v", idx+1, err)
			}
			if got.MaxMinor != wantMax || len(got.Histogram) != wantTopCount ||
				got.RestMinor != wantRest || got.RestSharePercent != wantRestShare || got.RestWidthPercent != wantRestWidth {
				t.Fatalf("line %d: got (max=%d, top=%d, rest=%d, restShare=%d, restWidth=%d), want (%d, %d, %d, %d, %d)",
					idx+1, got.MaxMinor, len(got.Histogram), got.RestMinor, got.RestSharePercent, got.RestWidthPercent,
					wantMax, wantTopCount, wantRest, wantRestShare, wantRestWidth)
			}
			if len(got.Rows) != len(amounts) {
				t.Fatalf("line %d: len(Rows) = %d, want %d", idx+1, len(got.Rows), len(amounts))
			}
			var histSum, rowSum int64
			for _, h := range got.Histogram {
				histSum += h.Amount
			}
			for i, r := range got.Rows {
				rowSum += r.Amount
				if r.SharePercent != wantShares[i] || r.HistogramPercent != wantWidths[i] {
					t.Fatalf("line %d row %d: got (share=%d, histWidth=%d), want (%d, %d)",
						idx+1, i, r.SharePercent, r.HistogramPercent, wantShares[i], wantWidths[i])
				}
			}
			if histSum+got.RestMinor != rowSum {
				t.Fatalf("line %d: histogram conservation broken: %d + %d != %d", idx+1, histSum, got.RestMinor, rowSum)
			}

		case "tag":
			if len(fields) != 6 {
				t.Fatalf("line %d: tag has %d fields, want 6", idx+1, len(fields))
			}
			amt := parseInt(fields[1])
			prior := parseInt(fields[2])
			maxCat := parseInt(fields[3])
			wantDelta := parseInt(fields[4])
			wantWidth := parseInt(fields[5])

			rows, err := BuildTagRows([]reports.TagSpend{{Tag: "t", Amount: amt, Prior: prior}}, maxCat)
			if err != nil {
				t.Fatalf("line %d: BuildTagRows err = %v", idx+1, err)
			}
			row := rows[0]
			if row.HasDelta != (prior > 0) || row.PriorZero != (prior == 0 && amt > 0) {
				t.Fatalf("line %d: flags = (HasDelta=%v, PriorZero=%v) for amt=%d prior=%d",
					idx+1, row.HasDelta, row.PriorZero, amt, prior)
			}
			if row.DeltaPercent != wantDelta || row.WidthPercent != wantWidth {
				t.Fatalf("line %d: got (delta=%d, width=%d), want (%d, %d)",
					idx+1, row.DeltaPercent, row.WidthPercent, wantDelta, wantWidth)
			}

		case "adherence":
			if len(fields) != 6 {
				t.Fatalf("line %d: adherence has %d fields, want 6", idx+1, len(fields))
			}
			spent := parseInt(fields[1])
			limit := parseInt(fields[2])
			wantState := AdherenceState(fields[3])
			wantOver := parseInt(fields[4])
			wantPct := parseInt(fields[5])

			if gotState := adherenceState(spent, limit); gotState != wantState {
				t.Fatalf("line %d: adherenceState(%d, %d) = %q, want %q", idx+1, spent, limit, gotState, wantState)
			}
			if gotPct := annualPercent(spent, limit); gotPct != wantPct {
				t.Fatalf("line %d: annualPercent(%d, %d) = %d, want %d", idx+1, spent, limit, gotPct, wantPct)
			}
			var gotOver int64
			if spent > limit {
				gotOver = spent - limit
			}
			if gotOver != wantOver {
				t.Fatalf("line %d: over(%d, %d) = %d, want %d", idx+1, spent, limit, gotOver, wantOver)
			}
			// Also check through full BuildBudgetAdherence for non-negative spending that fits a yearly txn.
			if spent >= 0 && limit > 0 {
				bounds := make([]time.Time, 13)
				for i := range bounds {
					bounds[i] = time.Date(2026, time.Month(1+i), 1, 0, 0, 0, 0, time.UTC)
				}
				var ledger budgeting.NettedLedger
				if spent > 0 {
					ledger = budgeting.NettedLedger{{Date: bounds[0], CategoryID: "cat", Amount: money.New(-spent, "USD")}}
				}
				b := domain.Budget{ID: "y", CategoryID: "cat", Period: domain.PeriodYearly, Limit: money.New(limit, "USD")}
				res, err := BuildBudgetAdherence([]domain.Budget{b}, ledger, bounds, currency.Rates{Base: "USD"})
				if err != nil {
					t.Fatalf("line %d: BuildBudgetAdherence err = %v", idx+1, err)
				}
				if len(res.Rows) != 1 {
					t.Fatalf("line %d: BuildBudgetAdherence rows = %d, want 1", idx+1, len(res.Rows))
				}
				r := res.Rows[0]
				if r.AnnualState != wantState || r.AnnualOver != wantOver || r.AnnualPercent != wantPct {
					t.Fatalf("line %d: BuildBudgetAdherence = (%q, over=%d, pct=%d), want (%q, %d, %d)",
						idx+1, r.AnnualState, r.AnnualOver, r.AnnualPercent, wantState, wantOver, wantPct)
				}
			}

		case "customfield":
			if len(fields) != 6 {
				t.Fatalf("line %d: customfield has %d fields, want 6", idx+1, len(fields))
			}
			var cfIn []reports.CustomFieldSpend
			if fields[1] != "" {
				for i, item := range strings.Split(fields[1], ",") {
					pair := strings.Split(item, ":")
					if len(pair) != 2 {
						t.Fatalf("line %d: malformed customfield item %q", idx+1, item)
					}
					val := fmt.Sprintf("v%d", i)
					if pair[0] == "1" {
						val = ""
					}
					cfIn = append(cfIn, reports.CustomFieldSpend{Value: val, Amount: parseInt(pair[1])})
				}
			}
			wantTot := parseInt(fields[2])
			wantNoVal := parseInt(fields[3])
			wantPct := int(parseInt(fields[4]))
			wantDom := fields[5] == "1"

			got, err := BuildCustomFieldReview(cfIn)
			if err != nil {
				t.Fatalf("line %d: BuildCustomFieldReview err = %v", idx+1, err)
			}
			if got.TotalMinor != wantTot || got.NoValueMinor != wantNoVal ||
				got.NoValuePercent != wantPct || got.DominantUnvalued != wantDom {
				t.Fatalf("line %d: got (tot=%d, noVal=%d, pct=%d, dom=%v), want (%d, %d, %d, %v)",
					idx+1, got.TotalMinor, got.NoValueMinor, got.NoValuePercent, got.DominantUnvalued,
					wantTot, wantNoVal, wantPct, wantDom)
			}
			var valuedSum int64
			for _, row := range cfIn {
				if row.Value != "" {
					valuedSum += row.Amount
				}
			}
			if got.NoValueMinor+valuedSum != got.TotalMinor {
				t.Fatalf("line %d: custom field conservation broken: %d + %d != %d",
					idx+1, got.NoValueMinor, valuedSum, got.TotalMinor)
			}

		case "invest":
			if len(fields) != 4 {
				t.Fatalf("line %d: invest has %d fields, want 4", idx+1, len(fields))
			}
			gain := parseInt(fields[1])
			invested := parseInt(fields[2])
			wantRet := parseInt(fields[3])

			got, err := BuildInvestmentReview([]reports.AccountPerformance{
				{AccountID: "a", Invested: invested, Gain: gain},
			})
			if err != nil {
				t.Fatalf("line %d: BuildInvestmentReview err = %v", idx+1, err)
			}
			if got.HasReturn != (invested > 0) || got.TotalReturnTenthsPct != wantRet {
				t.Fatalf("line %d: got (has=%v, ret=%d), want (has=%v, ret=%d)",
					idx+1, got.HasReturn, got.TotalReturnTenthsPct, invested > 0, wantRet)
			}

		default:
			t.Fatalf("line %d: unknown vector kind %q", idx+1, kind)
		}
	}

	for _, kind := range []string{"flow", "category", "tag", "adherence", "customfield", "invest"} {
		if counts[kind] < 200 {
			t.Errorf("kind %q had only %d vectors, want >= 200", kind, counts[kind])
		}
	}
}

func TestBudgetAdherenceSkipsZeroWindowLimitFromHistory(t *testing.T) {
	// Non-monthly budget has a positive current limit ($100/wk), but LimitHistory
	// had 0 throughout Q1 2026. It must not be counted as evaluated or clean.
	bounds := []time.Time{day(time.January, 1), day(time.February, 1), day(time.March, 1), day(time.April, 1)}
	b := domain.Budget{
		ID:           "seasonal",
		CategoryID:   "food",
		Period:       domain.PeriodWeekly,
		Limit:        money.New(10000, "USD"),
		LimitHistory: map[string]int64{"2025-01-01": 0, "2026-06-01": 10000},
	}
	got, err := BuildBudgetAdherence([]domain.Budget{b}, nil, bounds, currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Rows) != 0 || got.Counted != 0 || got.Clean != 0 {
		t.Fatalf("inactive non-monthly budget counted as clean: %+v", got)
	}
}

func TestBudgetAdherenceAnnualExtremeSpentDoesNotOverflowOrUnderflow(t *testing.T) {
	bounds := make([]time.Time, 13)
	for i := range bounds {
		bounds[i] = time.Date(2026, time.Month(1+i), 1, 0, 0, 0, 0, time.UTC)
	}
	b := domain.Budget{ID: "tiny", CategoryID: "food", Period: domain.PeriodYearly, Limit: money.New(1, "USD")}
	huge := budgeting.NettedLedger{{Date: bounds[0], CategoryID: "food", Amount: money.New(-math.MaxInt64, "USD")}}
	got, err := BuildBudgetAdherence([]domain.Budget{b}, huge, bounds, currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatalf("huge overspend should clamp to 100%% instead of overflowing: %v", err)
	}
	if len(got.Rows) != 1 || got.Rows[0].AnnualPercent != 100 || got.Rows[0].AnnualOver != math.MaxInt64-1 || got.Rows[0].AnnualState != AdherenceOver {
		t.Fatalf("huge overspend row = %+v", got.Rows)
	}

	if pct := annualPercent(-500, 10000); pct != 0 {
		t.Fatalf("negative spent annualPercent = %d, want 0", pct)
	}
	if pct := annualPercent(math.MaxInt64, 1); pct != 100 {
		t.Fatalf("huge spent annualPercent = %d, want 100", pct)
	}
}

func TestCategoryReviewRatioOverflowReturnsEmptyModel(t *testing.T) {
	// When RestMinor/expense overflows int64 after scaling by 100, BuildCategoryReview
	// must return an empty CategoryReview alongside money.ErrOverflow.
	spending := make([]reports.CategorySpend, 14)
	for i := range 12 {
		spending[i] = reports.CategorySpend{CategoryID: fmt.Sprintf("top%d", i), Amount: 100}
	}
	spending[12] = reports.CategorySpend{CategoryID: "r1", Amount: math.MaxInt64 / 50}
	spending[13] = reports.CategorySpend{CategoryID: "r2", Amount: math.MaxInt64 / 50}
	got, err := BuildCategoryReview(spending, nil, nil, false, 12, 1)
	if !errors.Is(err, money.ErrOverflow) || len(got.Rows) != 0 || got.RestWidthPercent != 0 {
		t.Fatalf("overflowing category ratio returned partial model: %+v, %v", got, err)
	}
}
