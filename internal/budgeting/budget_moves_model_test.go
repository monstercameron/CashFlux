// SPDX-License-Identifier: MIT

package budgeting_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func budgetMovesRates() currency.Rates {
	return currency.Rates{
		Base: "USD",
		Rates: currency.Quotes(map[string]float64{
			"EUR": 1.13,
			"JPY": 0.0067,
			"KWD": 3.25,
			"VND": 0.00004,
		}),
	}
}

func budgetMovesCurrency(t *testing.T, id int64) string {
	t.Helper()
	switch id {
	case 0:
		return "USD"
	case 1:
		return "EUR"
	case 2:
		return "JPY"
	case 3:
		return "KWD"
	case 4:
		return "VND"
	case 5:
		return "PLN"
	default:
		t.Fatalf("unknown currency id %d", id)
		return ""
	}
}

func budgetMovesPeriod(t *testing.T, code int64) domain.Period {
	t.Helper()
	switch code {
	case 0:
		return domain.PeriodMonthly
	case 1:
		return domain.PeriodWeekly
	case 2:
		return domain.PeriodBiweekly
	case 3:
		return domain.PeriodSemimonthly
	case 4:
		return domain.PeriodQuarterly
	case 5:
		return domain.PeriodYearly
	default:
		t.Fatalf("unknown period code %d", code)
		return ""
	}
}

func parseBudgetMovesInts(t *testing.T, row int, line string) []int64 {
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

// TestAnnualGridMatchesTheProvedModel compares budgeting.BuildAnnualGrid against
// formal/lean/CashFlux/BudgetMoves.lean via budget-moves-annual.tsv (kinds 0 and 1),
// checking the months and the year across all 6 cadences, currencies (USD, EUR, JPY, KWD, VND),
// TrackingOnly, EffectiveFrom (mid-month, day 31, leap Feb 29), and shared-category deduplication.
func TestAnnualGridMatchesTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-annual.tsv")
	checkedSingle, checkedMulti := 0, 0
	for idx, line := range lines {
		v := parseBudgetMovesInts(t, idx+1, line)
		switch v[0] {
		case 0:
			checkedSingle++
			checkAnnualSingleVector(t, idx+1, v)
		case 1:
			checkedMulti++
			checkAnnualMultiVector(t, idx+1, v)
		default:
			t.Fatalf("row %d: unknown kind %d", idx+1, v[0])
		}
	}
	if checkedSingle < 60 || checkedMulti < 4 {
		t.Fatalf("checked single=%d multi=%d, want >= 60 and >= 4", checkedSingle, checkedMulti)
	}
}

func checkAnnualSingleVector(t *testing.T, row int, v []int64) {
	t.Helper()
	year, cur := int(v[1]), budgetMovesCurrency(t, v[2])
	period, base := budgetMovesPeriod(t, v[3]), v[4]
	startMonth, startDay, trk := int(v[5]), int(v[6]), v[7] == 1
	wantTot := v[20]

	b := domain.Budget{
		ID: "b1", Name: "B1", CategoryID: "c1", Period: period,
		Limit: money.New(base, cur), TrackingOnly: trk,
	}
	if startMonth == 12 {
		b.EffectiveFrom = time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC)
	} else if startMonth > 0 || startDay > 1 {
		b.EffectiveFrom = time.Date(year, time.Month(startMonth+1), startDay, 0, 0, 0, 0, time.UTC)
	}
	covers := map[string]map[string]bool{"b1": {"c1": true}}
	now := time.Date(year, 3, 18, 0, 0, 0, 0, time.UTC)
	grid, err := budgeting.BuildAnnualGrid([]domain.Budget{b}, nil, year, budgetMovesRates(), time.Sunday, now, covers)
	if err != nil {
		t.Fatalf("row %d: BuildAnnualGrid err: %v", row, err)
	}
	if len(grid.Rows) != 1 || grid.Rows[0].Error != nil {
		t.Fatalf("row %d: unexpected rows %+v", row, grid.Rows)
	}
	var sum int64
	for m := 0; m < 12; m++ {
		got := grid.Rows[0].Cells[m].Plan.Amount
		want := v[8+m]
		if got != want {
			t.Fatalf("row %d (year=%d %s %s base=%d start=%d/%d trk=%t) month %d: got %d, want %d",
				row, year, cur, period, base, startMonth+1, startDay, trk, m+1, got, want)
		}
		sum += got
	}
	if grid.Rows[0].PlanTotal.Amount != wantTot || grid.GrandPlan.Amount != wantTot || sum > wantTot+6 || sum < wantTot-6 {
		t.Fatalf("row %d: PlanTotal=%d GrandPlan=%d sum=%d, want %d",
			row, grid.Rows[0].PlanTotal.Amount, grid.GrandPlan.Amount, sum, wantTot)
	}
}

func checkAnnualMultiVector(t *testing.T, row int, v []int64) {
	t.Helper()
	gridYear, lim0, lim1, savLim := int(v[1]), v[4], v[5], v[6]
	sharedSpend, onlySpend0, wantPlan, wantActual := v[7], v[8], v[9], v[10]

	bs := []domain.Budget{
		{ID: "b0", Name: "B0", CategoryID: "shared", CategoryIDs: []string{"shared", "only0"}, Period: domain.PeriodMonthly, Limit: money.New(lim0, "USD")},
		{ID: "b1", Name: "B1", CategoryID: "shared", Period: domain.PeriodMonthly, Limit: money.New(lim1, "USD")},
		{ID: "bsav", Name: "Sav", CategoryID: "sav", Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: money.New(savLim, "USD")},
	}
	covers := map[string]map[string]bool{
		"b0":   {"shared": true, "only0": true},
		"b1":   {"shared": true},
		"bsav": {"sav": true},
	}
	var txns []domain.Transaction
	if sharedSpend > 0 {
		txns = append(txns, domain.Transaction{ID: "t1", AccountID: "chk", CategoryID: "shared", Date: time.Date(gridYear, 2, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-sharedSpend, "USD")})
	}
	if onlySpend0 > 0 {
		txns = append(txns, domain.Transaction{ID: "t2", AccountID: "chk", CategoryID: "only0", Date: time.Date(gridYear, 2, 11, 0, 0, 0, 0, time.UTC), Amount: money.New(-onlySpend0, "USD")})
	}
	now := time.Date(int(v[2]), time.Month(v[3]+1), 15, 0, 0, 0, 0, time.UTC)
	grid, err := budgeting.BuildAnnualGrid(bs, budgeting.NewNettedLedger(txns), gridYear, budgetMovesRates(), time.Sunday, now, covers)
	if err != nil {
		t.Fatalf("row %d: BuildAnnualGrid err: %v", row, err)
	}
	if grid.GrandPlan.Amount != wantPlan || grid.GrandActual.Amount != wantActual {
		t.Fatalf("row %d: GrandPlan=%d GrandActual=%d, want %d, %d",
			row, grid.GrandPlan.Amount, grid.GrandActual.Amount, wantPlan, wantActual)
	}
}

// TestAdjustAllAndFlexPlanMatchTheProvedModel compares budgeting.AdjustAllPreviewBPS and
// budgeting.FlexPlan.Over against formal/lean/CashFlux/BudgetMoves.lean via
// budget-moves-adjust.tsv (kinds 0 and 5).
func TestAdjustAllAndFlexPlanMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-adjust.tsv")
	checkedAdj, checkedFlex := 0, 0
	for idx, line := range lines {
		v := parseBudgetMovesInts(t, idx+1, line)
		switch v[0] {
		case 0:
			checkedAdj++
			checkAdjustAllVector(t, idx+1, v)
		case 5:
			checkedFlex++
			checkFlexOverVector(t, idx+1, v)
		}
	}
	if checkedAdj < 45 || checkedFlex < 4 {
		t.Fatalf("checked adjust=%d flex=%d, want >= 45 and >= 4", checkedAdj, checkedFlex)
	}
}

func checkAdjustAllVector(t *testing.T, row int, v []int64) {
	t.Helper()
	h, forGood := v[1], v[2] == 1
	p0, c0, base0, ov0, trk0 := budgetMovesPeriod(t, v[3]), budgetMovesCurrency(t, v[4]), v[5], v[6], v[7] == 1
	p1, c1, base1, ov1, trk1 := budgetMovesPeriod(t, v[8]), budgetMovesCurrency(t, v[9]), v[10], v[11], v[12] == 1
	wantOK, wantLines, wantHasTot, wantBefore, wantAfter := v[13] == 1, int(v[14]), v[15] == 1, v[16], v[17]

	scope := budgeting.AdjustThisPeriod
	if forGood {
		scope = budgeting.AdjustEveryPeriod
	}
	bs := []domain.Budget{
		{ID: "b0", Name: "B0", CategoryID: "c0", Period: p0, Limit: money.New(base0, c0), TrackingOnly: trk0},
		{ID: "b1", Name: "B1", CategoryID: "c1", Period: p1, Limit: money.New(base1, c1), TrackingOnly: trk1},
	}
	overlays := budgeting.AdjustOverlays{"b0": ov0, "b1": ov1}
	pctValid := h != 0 && h >= -9000 && h <= 50000
	if !pctValid {
		if wantOK {
			t.Fatalf("row %d: invalid pct %d unexpectedly expected OK", row, h)
		}
		return
	}
	got := budgeting.AdjustAllPreviewBPS(bs, h, scope, overlays)
	if !wantOK {
		tooLarge := false
		for _, l := range got.Lines {
			if l.After > 100_000_000_000_000 {
				tooLarge = true
			}
		}
		if got.Error == nil && !tooLarge {
			t.Fatalf("row %d: expected arithmetic/too-large rejection for h=%d, got %+v", row, h, got)
		}
		return
	}
	if got.Error != nil {
		t.Fatalf("row %d: unexpected error: %v", row, got.Error)
	}
	if len(got.Lines) != wantLines {
		t.Fatalf("row %d: lines=%d, want %d (%+v)", row, len(got.Lines), wantLines, got)
	}
	if wantHasTot && (got.MixedCurrency || got.TotalBefore != wantBefore || got.TotalAfter != wantAfter) {
		t.Fatalf("row %d: totals=(%d -> %d, mixedC=%t), want (%d -> %d)", row, got.TotalBefore, got.TotalAfter, got.MixedCurrency, wantBefore, wantAfter)
	}
}

func checkFlexOverVector(t *testing.T, row int, v []int64) {
	t.Helper()
	amt0, d0, m0 := v[1], int(v[2]), int(v[3])
	amt1, d1, m1 := v[4], int(v[5]), int(v[6])
	wantTot := v[7]

	// Pick calendar year & two consecutive months whose day counts match (m0, m1).
	year, firstMonth := 2026, time.January
	if m1 == 29 {
		year, firstMonth = 2028, time.January
	} else if m1 == 30 {
		year, firstMonth = 2026, time.March
	}
	start := time.Date(year, firstMonth, m0-d0+1, 0, 0, 0, 0, time.UTC)
	end := time.Date(year, firstMonth+1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d1)
	plan := budgeting.FlexPlan{
		Usual: money.New(amt0, "USD"),
		Only:  map[string]money.Money{time.Date(year, firstMonth+1, 1, 0, 0, 0, 0, time.UTC).Format("2006-01"): money.New(amt1, "USD")},
	}
	got, err := plan.Over(start, end, plan.In, budgetMovesRates())
	if err != nil {
		t.Fatalf("row %d: FlexPlan.Over err: %v", row, err)
	}
	if got.Amount != wantTot {
		t.Fatalf("row %d: FlexPlan.Over(%s..%s) = %d, want %d", row, start.Format("2006-01-02"), end.Format("2006-01-02"), got.Amount, wantTot)
	}
}

// TestTrueUpAndPaceMarkerMatchTheProvedModel compares budgeting.SuggestTrueUps,
// budgeting.ProjectPaceMarker, and budgeting.ActivePeriod against
// formal/lean/CashFlux/BudgetMoves.lean via budget-moves-explain.tsv (kinds 1, 2, 7).
func TestTrueUpAndPaceMarkerMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-explain.tsv")
	checkedTU, checkedPM, checkedAP := 0, 0, 0
	for idx, line := range lines {
		v := parseBudgetMovesInts(t, idx+1, line)
		switch v[0] {
		case 1:
			checkedTU++
			checkTrueUpVector(t, idx+1, v)
		case 2:
			checkedPM++
			checkPaceMarkerVector(t, idx+1, v)
		case 7:
			checkedAP++
			checkActivePeriodVector(t, idx+1, v)
		}
	}
	if checkedTU < 9 || checkedPM < 35 || checkedAP < 30 {
		t.Fatalf("checked trueUp=%d paceMarker=%d activePeriod=%d, want >= 9, >= 35, >= 30", checkedTU, checkedPM, checkedAP)
	}
}

func checkActivePeriodVector(t *testing.T, row int, v []int64) {
	t.Helper()
	period, base := budgetMovesPeriod(t, v[1]), v[2]
	periodDays, activeDays := int(v[3]), int(v[4])
	preSpend, postSpend := v[5], v[6]
	wantBase, wantSpent, wantLeft, wantNextLimit := v[7], v[8], v[9], v[10]

	var start, end time.Time
	switch period {
	case domain.PeriodWeekly:
		start, end = time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 22, 0, 0, 0, 0, time.UTC)
	case domain.PeriodMonthly:
		start, end = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	case domain.PeriodQuarterly:
		start, end = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	case domain.PeriodYearly:
		start, end = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	default:
		t.Fatalf("row %d: unsupported period %s", row, period)
	}
	if gotDays := int(end.Sub(start) / (24 * time.Hour)); gotDays != periodDays {
		t.Fatalf("row %d: period %s days=%d, vector=%d", row, period, gotDays, periodDays)
	}
	eff := end.AddDate(0, 0, -activeDays)
	if activeDays == 0 {
		eff = end
	}
	b := domain.Budget{
		ID: "b1", Name: "Food", CategoryID: "c1", Period: period,
		Limit: money.New(base, "USD"), EffectiveFrom: eff,
		LimitHistory: map[string]int64{eff.Format(time.DateOnly): base},
		Rollover:     true, RolloverStart: start,
	}
	win, err := budgeting.ActivePeriod(b, start, end)
	if err != nil {
		t.Fatalf("row %d: ActivePeriod err: %v", row, err)
	}
	if win.Active != (activeDays > 0) || win.Base.Amount != wantBase {
		t.Fatalf("row %d: ActivePeriod=(active=%t base=%d), want (%t, %d)", row, win.Active, win.Base.Amount, activeDays > 0, wantBase)
	}
	var txns []domain.Transaction
	if preSpend > 0 && eff.After(start) {
		txns = append(txns, domain.Transaction{
			ID: "pre", AccountID: "chk", CategoryID: "c1", Date: start, Amount: money.New(-preSpend, "USD"),
		})
	}
	if postSpend > 0 && activeDays > 0 {
		txns = append(txns, domain.Transaction{
			ID: "post", AccountID: "chk", CategoryID: "c1", Date: eff, Amount: money.New(-postSpend, "USD"),
		})
	}
	ledger := budgeting.NewNettedLedger(txns)
	in := budgeting.ViewInput{
		Ledger: &ledger, Transactions: txns, Rates: currency.Rates{Base: "USD"}, Base: "USD",
		Period: budgeting.ViewPeriod{Anchor: start, Now: end, WeekStart: time.Sunday},
	}
	got := budgeting.EvaluateViewBudget(b, in)
	if !got.Valid {
		t.Fatalf("row %d: EvaluateViewBudget invalid: %v", row, got.Error)
	}
	if got.Status.Base.Amount != wantBase || got.Status.Spent.Amount != wantSpent || got.Status.Remaining.Amount != wantLeft {
		t.Fatalf("row %d: opening=(base=%d spent=%d left=%d), want (%d, %d, %d)",
			row, got.Status.Base.Amount, got.Status.Spent.Amount, got.Status.Remaining.Amount, wantBase, wantSpent, wantLeft)
	}
	if activeDays > 0 {
		in.Period.Anchor, in.Period.Now = end, end.AddDate(0, 0, 1)
		next := budgeting.EvaluateViewBudget(b, in)
		if !next.Valid || next.Status.Limit.Amount != wantNextLimit {
			t.Fatalf("row %d: next period limit=%d (valid=%t), want %d", row, next.Status.Limit.Amount, next.Valid, wantNextLimit)
		}
	}
}

func checkTrueUpVector(t *testing.T, row int, v []int64) {
	t.Helper()
	cur := budgetMovesCurrency(t, v[1])
	isMonthly, isSav, trk := v[2] == 1, v[3] == 1, v[4] == 1
	months, limit, learned := int(v[5]), v[6], v[7]
	wantSome, wantSug := v[8] == 1, v[9]

	period := domain.PeriodMonthly
	if !isMonthly {
		period = domain.PeriodWeekly
	}
	dir := domain.DirectionSpend
	if isSav {
		dir = domain.DirectionSave
	}
	b := domain.Budget{
		ID: "b1", Name: "B1", CategoryID: "c1", Period: period,
		Direction: dir, TrackingOnly: trk, Limit: money.New(limit, cur),
	}
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	var txns []domain.Transaction
	for i := 1; i <= months; i++ {
		d := time.Date(2026, time.Month(7-i), 10, 0, 0, 0, 0, time.UTC)
		txns = append(txns, domain.Transaction{
			ID: strconv.Itoa(i), AccountID: "chk", CategoryID: "c1", Date: d, Amount: money.New(-learned, cur),
		})
	}
	cats := []domain.Category{{ID: "c1", Name: "C1", Kind: domain.KindExpense}}
	got, err := budgeting.SuggestTrueUps([]domain.Budget{b}, budgeting.NewNettedLedger(txns), cats, now, budgetMovesRates())
	if err != nil {
		t.Fatalf("row %d: SuggestTrueUps err: %v", row, err)
	}
	if !wantSome {
		if len(got) != 0 {
			t.Fatalf("row %d: expected no true-up, got %+v", row, got)
		}
		return
	}
	if len(got) != 1 || got[0].SuggestedMinor != wantSug {
		t.Fatalf("row %d: SuggestTrueUps = %+v, want suggested=%d", row, got, wantSug)
	}
}

func checkPaceMarkerVector(t *testing.T, row int, v []int64) {
	t.Helper()
	lim, spent, committed := v[1], v[2], v[3]
	elapsed, span, isSav := int(v[4]), int(v[5]), v[6] == 1
	wantIdeal, wantDelta, wantHot, wantPct := v[7], v[8], v[9] == 1, int(v[10])

	dir := domain.DirectionSpend
	if isSav {
		dir = domain.DirectionSave
	}
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, span)
	now := start.AddDate(0, 0, elapsed)
	st := budgeting.Status{
		Budget:    domain.Budget{ID: "b1", Direction: dir, Limit: money.New(lim, "USD")},
		Limit:     money.New(lim, "USD"),
		Spent:     money.New(spent, "USD"),
		Remaining: money.New(lim-spent, "USD"),
	}
	got := budgeting.ProjectPaceMarker(st, money.New(committed, "USD"), start, end, now)
	if got.Error != nil {
		t.Fatalf("row %d: ProjectPaceMarker err: %v", row, got.Error)
	}
	if got.Ideal.Amount != wantIdeal || got.Delta.Amount != wantDelta || got.Hot != wantHot || got.MarkerPct != wantPct {
		t.Fatalf("row %d: PaceMarker = (ideal=%d delta=%d hot=%t pct=%d), want (%d, %d, %t, %d)",
			row, got.Ideal.Amount, got.Delta.Amount, got.Hot, got.MarkerPct, wantIdeal, wantDelta, wantHot, wantPct)
	}
}

// TestStandingCoverSharesMatchTheProvedModel compares budgeting.StandingCoverShares against
// formal/lean/CashFlux/BudgetMoves.lean via budget-moves-cover.tsv (kind 2).
func TestStandingCoverSharesMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-cover.tsv")
	checked := 0
	now := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	for idx, line := range lines {
		v := parseBudgetMovesInts(t, idx+1, line)
		if v[0] != 2 {
			continue
		}
		checked++
		cur := budgetMovesCurrency(t, v[1])
		amt, c0, w0, c1, w1 := v[2], v[3], int(v[4]), v[5], int(v[6])
		wantOK, wantG0, wantG1 := v[7] == 1, v[8], v[9]

		dest := domain.Budget{
			ID: "dest", Name: "Dest", CategoryID: "cd", Period: domain.PeriodMonthly,
			Limit: money.New(1000, cur),
			RecurringCover: &domain.RecurringCover{
				AmountMinor: amt,
				Sources: []domain.CoverShare{
					{BudgetID: "s0", Weight: w0},
					{BudgetID: "s1", Weight: w1},
				},
			},
		}
		s0 := domain.Budget{ID: "s0", Name: "S0", CategoryID: "cs0", Period: domain.PeriodMonthly, Limit: money.New(c0+1, cur)}
		s1 := domain.Budget{ID: "s1", Name: "S1", CategoryID: "cs1", Period: domain.PeriodMonthly, Limit: money.New(c1+1, cur)}
		in := budgeting.ViewInput{
			Rates:  budgetMovesRates(),
			Base:   "USD",
			Period: budgeting.ViewPeriod{Anchor: now, Now: now, WeekStart: time.Sunday},
		}
		got, err := budgeting.StandingCoverShares(dest, []domain.Budget{dest, s0, s1}, in, nil)
		if !wantOK {
			if err == nil {
				t.Fatalf("row %d: expected short error, got %+v", idx+1, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("row %d: StandingCoverShares unexpected err: %v", idx+1, err)
		}
		if got["s0"].Amount != wantG0 || got["s1"].Amount != wantG1 {
			t.Fatalf("row %d: shares=(s0:%d, s1:%d), want (%d, %d)", idx+1, got["s0"].Amount, got["s1"].Amount, wantG0, wantG1)
		}
	}
	if checked < 40 {
		t.Fatalf("checked only %d standing cover vectors, want >= 40", checked)
	}
}
