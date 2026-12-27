// SPDX-License-Identifier: MIT

package budgeting

import (
	"bufio"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestBudgetCoreMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "budget-core.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	stateOf := func(n int64) State {
		switch n {
		case 0:
			return StateOK
		case 1:
			return StateNear
		case 2:
			return StateOver
		default:
			t.Fatalf("unexpected state code %d", n)
			return ""
		}
	}
	dirOf := func(n int64) domain.BudgetDirection {
		if n == 1 {
			return domain.DirectionSave
		}
		return domain.DirectionSpend
	}
	allocStateOf := func(n int64) string {
		switch n {
		case 0:
			return ""
		case 1:
			return "empty"
		case 2:
			return "under"
		case 3:
			return "exact"
		case 4:
			return "over"
		default:
			t.Fatalf("unexpected alloc state code %d", n)
			return ""
		}
	}

	dayZero := time.Date(2006, time.January, 1, 0, 0, 0, 0, time.UTC) // Sunday
	paceBase := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	evalStart := time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	evalEnd := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	evalMid := time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}

	counts := map[int64]int{}
	lines := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); lines++ {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 19 {
			t.Fatalf("budget-core.tsv line %d has %d fields, want 19", lines+1, len(fields))
		}
		var v [19]int64
		for i, f := range fields {
			v[i], err = strconv.ParseInt(f, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", lines+1, i+1, err)
			}
		}
		counts[v[0]]++

		switch v[0] {
		case 0: // PercentSpent, reaches, classifyDirected, Evaluate, EvaluateRollup
			dir := dirOf(v[1])
			tracking := v[2] == 1
			lim, sp, bps := v[3], v[4], v[5]
			wantRem, wantPct, wantSt, wantReach := v[6], int(v[7]), stateOf(v[8]), v[9] == 1
			nearFrac := float64(bps) / 10000.0

			if !tracking {
				if got := PercentSpent(money.New(sp, "USD"), money.New(lim, "USD")); got != wantPct {
					t.Fatalf("line %d: PercentSpent(%d, %d) = %d, want %d", lines+1, sp, lim, got, wantPct)
				}
			}
			if got := reaches(sp, lim, nearFrac); got != wantReach {
				t.Fatalf("line %d: reaches(%d, %d, %.4f) = %v, want %v", lines+1, sp, lim, nearFrac, got, wantReach)
			}
			if !tracking {
				if got := classifyDirected(dir, money.New(sp, "USD"), money.New(lim, "USD"), nearFrac); got != wantSt {
					t.Fatalf("line %d: classifyDirected(%s, %d, %d, %.4f) = %s, want %s",
						lines+1, dir, sp, lim, nearFrac, got, wantSt)
				}
			}
			// Exercise exported Evaluate & EvaluateRollup whenever spent >= 0 and fits in a transaction.
			if sp >= 0 {
				b := domain.Budget{
					ID:           "b1",
					CategoryID:   "parent",
					Direction:    dir,
					TrackingOnly: tracking,
					Limit:        money.New(lim, "USD"),
					Scope:        domain.ScopeShared,
				}
				var txns []domain.Transaction
				var rollupTxns []domain.Transaction
				if sp > 0 {
					tx := domain.Transaction{ID: "t1", CategoryID: "parent", Amount: money.New(-sp, "USD"), Date: evalMid}
					rtx := domain.Transaction{ID: "t2", CategoryID: "child", Amount: money.New(-sp, "USD"), Date: evalMid}
					if dir == domain.DirectionSave {
						tx.TransferAccountID = "savings"
						rtx.TransferAccountID = "savings"
					}
					txns = append(txns, tx)
					rollupTxns = append(rollupTxns, rtx)
				}
				st, err := Evaluate(b, NettedLedger(txns), evalStart, evalEnd, rates, nearFrac)
				if err != nil {
					t.Fatalf("line %d: Evaluate: %v", lines+1, err)
				}
				if st.Spent.Amount != sp || st.Remaining.Amount != wantRem || st.Percent != wantPct || st.State != wantSt {
					t.Fatalf("line %d: Evaluate = (spent=%d rem=%d pct=%d st=%s), want (%d %d %d %s)",
						lines+1, st.Spent.Amount, st.Remaining.Amount, st.Percent, st.State, sp, wantRem, wantPct, wantSt)
				}
				rst, err := EvaluateRollup(b, NettedLedger(rollupTxns), evalStart, evalEnd, rates, nearFrac, map[string]bool{"child": true})
				if err != nil {
					t.Fatalf("line %d: EvaluateRollup: %v", lines+1, err)
				}
				if rst.Spent.Amount != sp || rst.Remaining.Amount != wantRem || rst.Percent != wantPct || rst.State != wantSt {
					t.Fatalf("line %d: EvaluateRollup = (spent=%d rem=%d pct=%d st=%s), want (%d %d %d %s)",
						lines+1, rst.Spent.Amount, rst.Remaining.Amount, rst.Percent, rst.State, sp, wantRem, wantPct, wantSt)
				}
			}

		case 1: // SummarizeRollupChecked
			mk := func(id string, hasErr, dirNum, sp, lim int64) Status {
				dir := dirOf(dirNum)
				st := Status{
					Budget:    domain.Budget{ID: id, Direction: dir},
					Spent:     money.New(sp, "USD"),
					Limit:     money.New(lim, "USD"),
					Remaining: money.New(lim-sp, "USD"),
					State:     classifyDirected(dir, money.New(sp, "USD"), money.New(lim, "USD"), DefaultNearThreshold),
				}
				if hasErr == 1 {
					st.Error = &BudgetEvaluationError{BudgetID: id, Operation: "test", Err: errors.New("boom")}
				}
				return st
			}
			got, err := SummarizeRollupChecked([]Status{
				mk("b1", v[1], v[2], v[3], v[4]),
				mk("b2", v[5], v[6], v[7], v[8]),
			})
			if err != nil {
				t.Fatalf("line %d: SummarizeRollupChecked: %v", lines+1, err)
			}
			if got.Excluded != int(v[9]) || got.OverCount != int(v[10]) || got.NearCount != int(v[11]) ||
				got.SpentMinor != v[12] || got.LimitMinor != v[13] || got.OverMinor != v[14] ||
				got.SavingsBudgetedMinor != v[15] || got.SavingsMovedMinor != v[16] {
				t.Fatalf("line %d: SummarizeRollupChecked = %+v, want excl=%d overC=%d nearC=%d spent=%d lim=%d overM=%d savB=%d savM=%d",
					lines+1, got, v[9], v[10], v[11], v[12], v[13], v[14], v[15], v[16])
			}

		case 2: // Day-grid PeriodRange & PeriodRangeAnchored
			pk, ws, ancOff, refOff := v[1], time.Weekday(v[2]), int(v[3]), int(v[4])
			wantS := dayZero.AddDate(0, 0, int(v[5]))
			wantE := dayZero.AddDate(0, 0, int(v[6]))
			ref := dayZero.AddDate(0, 0, refOff)
			var gotS, gotE time.Time
			switch pk {
			case 0:
				gotS, gotE = PeriodRange(domain.PeriodWeekly, ref, ws)
			case 1:
				gotS, gotE = PeriodRange(domain.PeriodBiweekly, ref, ws)
			case 2:
				anc := dayZero.AddDate(0, 0, ancOff)
				gotS, gotE = PeriodRangeAnchored(domain.PeriodBiweekly, ref, ws, anc)
			default:
				t.Fatalf("line %d: unexpected day period kind %d", lines+1, pk)
			}
			if !gotS.Equal(wantS) || !gotE.Equal(wantE) {
				t.Fatalf("line %d: pk=%d ws=%v ref=%s => [%s, %s), want [%s, %s)",
					lines+1, pk, ws, ref.Format("2006-01-02"),
					gotS.Format("2006-01-02"), gotE.Format("2006-01-02"),
					wantS.Format("2006-01-02"), wantE.Format("2006-01-02"))
			}

		case 3: // Calendar PeriodRange (semimonthly, monthly, quarterly, yearly)
			periods := []domain.Period{domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}
			p := periods[v[1]]
			dt := time.Date(int(v[2]), time.Month(v[3]), int(v[4]), 0, 0, 0, 0, time.UTC)
			wantS := time.Date(int(v[5]), time.Month(v[6]), int(v[7]), 0, 0, 0, 0, time.UTC)
			wantE := time.Date(int(v[8]), time.Month(v[9]), int(v[10]), 0, 0, 0, 0, time.UTC)
			gotS, gotE := PeriodRange(p, dt, time.Monday)
			if !gotS.Equal(wantS) || !gotE.Equal(wantE) {
				t.Fatalf("line %d: PeriodRange(%s, %s) = [%s, %s), want [%s, %s)",
					lines+1, p, dt.Format("2006-01-02"),
					gotS.Format("2006-01-02"), gotE.Format("2006-01-02"),
					wantS.Format("2006-01-02"), wantE.Format("2006-01-02"))
			}

		case 4: // ProjectPace & ProjectBudgetPace
			dir := dirOf(v[1])
			spent, limit, posted, sched := v[2], v[3], v[4], v[5]
			spanDays, nowOff := int(v[6]), int(v[7])
			start := paceBase
			end := paceBase.AddDate(0, 0, spanDays)
			now := paceBase.AddDate(0, 0, nowOff)
			st := Status{
				Budget:    domain.Budget{Direction: dir, Limit: money.New(limit, "USD")},
				Spent:     money.New(spent, "USD"),
				Limit:     money.New(limit, "USD"),
				Remaining: money.New(limit-spent, "USD"),
			}
			lp := ProjectPace(st, start, end, now)
			if lp.Error != nil {
				t.Fatalf("line %d: ProjectPace err: %v", lines+1, lp.Error)
			}
			if lp.Projected.Amount != v[8] || lp.OverBy.Amount != v[9] || lp.OnTrack != (v[10] == 1) {
				t.Fatalf("line %d: ProjectPace = (proj=%d over=%d onTrack=%v), want (%d %d %v)",
					lines+1, lp.Projected.Amount, lp.OverBy.Amount, lp.OnTrack, v[8], v[9], v[10] == 1)
			}
			bp := ProjectBudgetPace(st, money.New(posted, "USD"), money.New(sched, "USD"), int(v[18]), start, end, now)
			if bp.Error != nil {
				t.Fatalf("line %d: ProjectBudgetPace err: %v", lines+1, bp.Error)
			}
			if bp.Projected.Amount != v[11] || bp.OverBy.Amount != v[12] || bp.OnTrack != (v[13] == 1) ||
				bp.Committed.Amount != v[14] || bp.CommittedDominates != (v[15] == 1) ||
				bp.PeriodEnded != (v[16] == 1) || bp.EndedOverBy.Amount != v[17] {
				t.Fatalf("line %d: ProjectBudgetPace = (proj=%d over=%d onTrack=%v com=%d dom=%v ended=%v eOver=%d), want (%d %d %v %d %v %v %d)",
					lines+1, bp.Projected.Amount, bp.OverBy.Amount, bp.OnTrack,
					bp.Committed.Amount, bp.CommittedDominates, bp.PeriodEnded, bp.EndedOverBy.Amount,
					v[11], v[12], v[13] == 1, v[14], v[15] == 1, v[16] == 1, v[17])
			}

		case 5: // Generate5030WithRatesAndOverrides
			income := v[1]
			cats := []domain.Category{
				{ID: "n1", Name: "N1", Kind: domain.KindExpense},
				{ID: "n2", Name: "N2", Kind: domain.KindExpense},
				{ID: "w1", Name: "W1", Kind: domain.KindExpense},
				{ID: "w2", Name: "W2", Kind: domain.KindExpense},
				{ID: "s1", Name: "S1", Kind: domain.KindExpense},
			}
			overrides := map[string]Bucket{
				"n1": BucketNeeds, "n2": BucketNeeds,
				"w1": BucketWants, "w2": BucketWants,
				"s1": BucketSavings,
			}
			trailDay := time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC)
			now := time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC)
			var txns []domain.Transaction
			for idx, id := range []string{"n1", "n2", "w1", "w2", "s1"} {
				if amt := v[2+idx]; amt > 0 {
					txns = append(txns, domain.Transaction{
						ID: id, CategoryID: id, Amount: money.New(-amt, "USD"), Date: trailDay,
					})
				}
			}
			res, err := Generate5030WithRatesAndOverrides(income, cats, NettedLedger(txns), now, rates, overrides)
			if err != nil {
				t.Fatalf("line %d: Generate5030WithRatesAndOverrides: %v", lines+1, err)
			}
			if res.NeedsTarget != v[7] || res.WantsTarget != v[8] || res.SavingsTarget != v[9] {
				t.Fatalf("line %d: targets = (%d, %d, %d), want (%d, %d, %d)",
					lines+1, res.NeedsTarget, res.WantsTarget, res.SavingsTarget, v[7], v[8], v[9])
			}
			if income > 0 {
				if len(res.Proposals) != 5 {
					t.Fatalf("line %d: got %d proposals, want 5", lines+1, len(res.Proposals))
				}
				for i := 0; i < 5; i++ {
					if res.Proposals[i].LimitMinor != v[10+i] {
						t.Fatalf("line %d: proposal[%d] = %d, want %d", lines+1, i, res.Proposals[i].LimitMinor, v[10+i])
					}
				}
			} else if len(res.Proposals) != 0 {
				t.Fatalf("line %d: non-positive income produced %d proposals", lines+1, len(res.Proposals))
			}

		case 6: // Zero-based ResolveAllocation & ToAssign
			in := AllocationInput{Income: v[1], Rollover: v[2], Budgeted: v[3], Savings: v[4], Spent: v[5]}
			got, err := ResolveAllocation(in)
			if err != nil {
				t.Fatalf("line %d: ResolveAllocation: %v", lines+1, err)
			}
			if got.Pool != v[6] || got.Unassigned != v[7] || got.PlanPct != int(v[8]) ||
				got.State != allocStateOf(v[9]) || got.BudgetedPct != int(v[10]) ||
				got.OverPct != int(v[11]) || got.SavingsPct != int(v[12]) ||
				got.GapPct != int(v[13]) || got.MarkerPct != int(v[14]) ||
				got.SpentPct != int(v[15]) || got.AxisMax != v[16] {
				t.Fatalf("line %d: ResolveAllocation(%+v) = %+v, want pool=%d un=%d pct=%d st=%q bp=%d op=%d sp=%d gp=%d mk=%d stp=%d ax=%d",
					lines+1, in, got, v[6], v[7], v[8], allocStateOf(v[9]), v[10], v[11], v[12], v[13], v[14], v[15], v[16])
			}
			if got.Pool > 0 {
				if ta := ToAssign(got.Pool, got.Budgeted+got.Savings); ta != got.Unassigned {
					t.Fatalf("line %d: ToAssign(%d, %d) = %d, want %d", lines+1, got.Pool, got.Budgeted+got.Savings, ta, got.Unassigned)
				}
			}

		case 7: // Zero-based FundingRead
			f := FundingRead{Expected: v[1], Received: v[2], Assigned: v[3], Fixed: v[4]}
			if f.Adjustable() != v[5] || f.Unfunded() != v[6] || f.Shortfall() != v[7] ||
				f.ReceivedPct() != int(v[8]) || f.FullyFunded() != (v[6] == 0) {
				t.Fatalf("line %d: FundingRead(%+v) = (adj=%d unf=%d sh=%d rpct=%d), want (%d %d %d %d)",
					lines+1, f, f.Adjustable(), f.Unfunded(), f.Shortfall(), f.ReceivedPct(), v[5], v[6], v[7], v[8])
			}
			gotTenths := int64(math.Round(f.ReduceToFitPct() * 10))
			if gotTenths != v[9] {
				t.Fatalf("line %d: FundingRead(%+v).ReduceToFitPct() = %v (tenths=%d), want tenths=%d",
					lines+1, f, f.ReduceToFitPct(), gotTenths, v[9])
			}

		case 8: // Zero-based ZeroBasedIncomeChecked split attribution
			whole, sel1, a1, sel2, a2, selP, want := v[1], v[2] == 1, v[3], v[4] == 1, v[5], v[6] == 1, v[7]
			var chosen []string
			if sel1 {
				chosen = append(chosen, "inc1")
			}
			if sel2 {
				chosen = append(chosen, "inc2")
			}
			if selP {
				chosen = append(chosen, "incP")
			}
			sources := NewIncomeSources(nil, chosen)
			txns := []domain.Transaction{{
				ID: "pay1", CategoryID: "incP", Amount: money.New(whole, "USD"), Date: evalMid,
				Splits: []domain.CategorySplit{
					{CategoryID: "inc1", Amount: money.New(a1, "USD")},
					{CategoryID: "inc2", Amount: money.New(a2, "USD")},
				},
			}}
			got, err := ZeroBasedIncomeChecked(IncomeModeCategories, 0, 0, sources, txns, evalStart, evalEnd, "USD", rates)
			if err != nil {
				t.Fatalf("line %d: ZeroBasedIncomeChecked: %v", lines+1, err)
			}
			if got != want {
				t.Fatalf("line %d: ZeroBasedIncomeChecked = %d, want %d", lines+1, got, want)
			}

		default:
			t.Fatalf("line %d: unexpected kind %d", lines+1, v[0])
		}
	}
	if lines < 2000 {
		t.Fatalf("budget-core.tsv has only %d lines, want >= 2000", lines)
	}
	for k := int64(0); k <= 8; k++ {
		if counts[k] == 0 {
			t.Fatalf("kind %d had 0 vectors", k)
		}
	}
}

// TestBudgetCoreMultiCurrencyAndMissingRates checks multi-currency conversion and explicit errors
// on missing exchange rates across Evaluate, SummarizeRollupChecked, Generate5030WithRatesAndOverrides,
// and ZeroBasedIncomeChecked.
func TestBudgetCoreMultiCurrencyAndMissingRates(t *testing.T) {
	start := time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	mid := time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC)
	missingRates := currency.Rates{Base: "USD"} // no EUR rate

	b := domain.Budget{ID: "b1", CategoryID: "food", Limit: money.New(10000, "USD"), Scope: domain.ScopeShared}
	eurTxn := []domain.Transaction{{ID: "t1", CategoryID: "food", Amount: money.New(-5000, "EUR"), Date: mid}}
	if _, err := Evaluate(b, NettedLedger(eurTxn), start, end, missingRates, DefaultNearThreshold); err == nil {
		t.Error("Evaluate accepted EUR transaction with missing rate")
	}

	if _, err := SummarizeRollupChecked([]Status{
		{Budget: domain.Budget{ID: "b1"}, Spent: money.New(100, "USD"), Limit: money.New(200, "USD"), Remaining: money.New(100, "USD")},
		{Budget: domain.Budget{ID: "b2"}, Spent: money.New(100, "EUR"), Limit: money.New(200, "EUR"), Remaining: money.New(100, "EUR")},
	}); err == nil {
		t.Error("SummarizeRollupChecked accepted mixed USD and EUR statuses")
	}

	cats := []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}}
	trailEur := []domain.Transaction{{ID: "t1", CategoryID: "food", Amount: money.New(-5000, "EUR"), Date: time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC)}}
	if _, err := Generate5030WithRatesAndOverrides(100000, cats, NettedLedger(trailEur), mid, missingRates, nil); err == nil {
		t.Error("Generate5030WithRatesAndOverrides accepted EUR trailing spend with missing rate")
	}

	incEur := []domain.Transaction{{ID: "i1", CategoryID: "sal", Amount: money.New(50000, "EUR"), Date: mid}}
	if _, err := ZeroBasedIncomeChecked(IncomeModeAll, 0, 0, IncomeSources{}, incEur, start, end, "USD", missingRates); err == nil {
		t.Error("ZeroBasedIncomeChecked accepted EUR income with missing rate")
	}
}
