// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reportview"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

func usdAmt(minor int64) money.Money { return money.New(minor, "USD") }

func utcDay(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func roundHalfAway(amount, num, den int64) int64 {
	got, err := money.MulDiv(amount, num, den, money.RoundHalfAwayFromZero)
	if err != nil {
		panic(err)
	}
	return got
}

// TestBudgetMidPeriodStartAllReadersAgree verifies that one unified rule holds across every
// reader — Budgets page and totals, Year plan, MonthPlan ("Plan everything"), Covering, Closing,
// Why over, Home, Reports, and Assistant — for day-1, mid-month, and last-day starts across
// weekly, monthly, quarterly, and yearly budgets, both without and with carry-over.
func TestBudgetMidPeriodStartAllReadersAgree(t *testing.T) {
	// Exact Finding 3 regression case: monthly $500 starting 15 March with $100 spent on 18 March
	// (plus a $60 pre-start expense on 10 March that must be unbudgeted, never counted against it).
	t.Run("finding_3_monthly_500_march_15", func(t *testing.T) {
		runMidPeriodReadersCase(t, midPeriodCase{
			period: domain.PeriodMonthly, limit: 50000,
			effectiveFrom: utcDay(2026, time.March, 15),
			now:           utcDay(2026, time.March, 18),
			preSpend:      6000, preDay: utcDay(2026, time.March, 10),
			postSpend: 10000, postDay: utcDay(2026, time.March, 18),
			wantPeriodLimit: 27419, wantMonthPlan: 27419,
		})
	})

	// Full matrix: 4 cadences × 3 start days (day 1, mid-month, last day) × (no carry-over, carry-over).
	// Amounts are chosen so monthly equivalents are exact whole cents across all cadences.
	cadences := []struct {
		period domain.Period
		limit  int64 // per own period (all normalize cleanly in USD)
	}{
		{domain.PeriodWeekly, 15000},     // $150/wk -> $650.00/mo exact
		{domain.PeriodMonthly, 50000},    // $500/mo -> $500.00/mo
		{domain.PeriodQuarterly, 150000}, // $1,500/qtr -> $500.00/mo
		{domain.PeriodYearly, 600000},    // $6,000/yr -> $500.00/mo
	}
	starts := []struct {
		name     string
		startDay int
		nowDay   int
		postDay  int
		preDay   int
	}{
		{"day1", 1, 4, 4, 0},
		{"mid_month", 15, 18, 18, 10},
		{"mid_week_wed", 18, 19, 19, 16},
		{"last_day", 31, 31, 31, 20},
	}

	for _, cad := range cadences {
		for _, st := range starts {
			for _, rollover := range []bool{false, true} {
				for _, over := range []bool{false, true} {
					name := fmt.Sprintf("%s/%s/rollover=%t/over=%t", cad.period, st.name, rollover, over)
					t.Run(name, func(t *testing.T) {
						eff := utcDay(2026, time.March, st.startDay)
						now := utcDay(2026, time.March, st.nowDay)
						pStart, pEnd := budgeting.PeriodRange(cad.period, eff, time.Sunday)
						pDays := int64(dateutil.DaysBetween(pStart, pEnd))
						aDays := int64(dateutil.DaysBetween(eff, pEnd))
						wantLimit := roundHalfAway(cad.limit, aDays, pDays)

						mStart, mEnd := utcDay(2026, time.March, 1), utcDay(2026, time.April, 1)
						mEquiv, err := budgeting.PeriodEquivalent(usdAmt(cad.limit), cad.period, domain.PeriodMonthly)
						if err != nil {
							t.Fatal(err)
						}
						wantMonthPlan := roundHalfAway(mEquiv.Amount, int64(dateutil.DaysBetween(eff, mEnd)), int64(dateutil.DaysBetween(mStart, mEnd)))

						postSpend := int64(1000) // $10 under limit (even for last-day monthly $16.13)
						if over {
							postSpend = wantLimit + 2500 // $25 over prorated limit
						}
						tc := midPeriodCase{
							period: cad.period, limit: cad.limit, effectiveFrom: eff, now: now,
							rollover: rollover, postSpend: postSpend, postDay: utcDay(2026, time.March, st.postDay),
							wantPeriodLimit: wantLimit, wantMonthPlan: wantMonthPlan,
						}
						if st.preDay > 0 {
							tc.preSpend = 6000
							tc.preDay = utcDay(2026, time.March, st.preDay)
						}
						runMidPeriodReadersCase(t, tc)
					})
				}
			}
		}
	}
}

type midPeriodCase struct {
	period          domain.Period
	limit           int64
	effectiveFrom   time.Time
	now             time.Time
	rollover        bool
	preSpend        int64
	preDay          time.Time
	postSpend       int64
	postDay         time.Time
	wantPeriodLimit int64
	wantMonthPlan   int64
}

func seedMidPeriodHousehold(t *testing.T, tc midPeriodCase) (*kerneltest.Fixture, domain.Budget) {
	t.Helper()
	f := kerneltest.New(t)
	f.Clock.Set(tc.now.Add(12 * time.Hour))
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "chk", Name: "Checking", Type: domain.TypeChecking, Currency: "USD",
		OpeningBalance: usdAmt(2_000_000), BalanceAsOf: utcDay(2026, time.January, 1),
	})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "buffer", Name: "Buffer", Kind: domain.KindExpense},
	)
	b := domain.Budget{
		ID: "b-food", Name: "Food", CategoryID: "food",
		OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: tc.period, Limit: usdAmt(tc.limit),
		EffectiveFrom: tc.effectiveFrom,
		LimitHistory:  map[string]int64{tc.effectiveFrom.Format(time.DateOnly): tc.limit},
		Rollover:      tc.rollover,
	}
	if tc.rollover {
		pStart, _ := budgeting.PeriodRange(tc.period, tc.effectiveFrom, time.Sunday)
		b.RolloverStart = pStart
	}
	// A donor budget so CoverOffer can verify exact needed cover when b-food is over.
	donor := domain.Budget{
		ID: "b-buf", Name: "Buffer", CategoryID: "buffer",
		OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: usdAmt(1_000_000),
		EffectiveFrom: utcDay(2026, time.January, 1),
	}
	kerneltest.Seed(t, f, kernel.Budgets, b, donor)
	var txns []domain.Transaction
	if tc.preSpend > 0 {
		txns = append(txns, domain.Transaction{
			ID: "tx-pre", AccountID: "chk", CategoryID: "food", Payee: "Early Mart",
			Date: tc.preDay, Amount: usdAmt(-tc.preSpend),
		})
	}
	txns = append(txns, domain.Transaction{
		ID: "tx-post", AccountID: "chk", CategoryID: "food", Payee: "Main Market",
		Date: tc.postDay, Amount: usdAmt(-tc.postSpend),
	})
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
	return f, b
}

func runMidPeriodReadersCase(t *testing.T, tc midPeriodCase) {
	t.Helper()
	f, b := seedMidPeriodHousehold(t, tc)
	ctx := t.Context()
	bAPI := budgets.New(f.Kernel)
	dAPI := dashboard.New(f.Kernel)
	aAPI := assistant.New(f.Kernel)

	marView := budgets.View{From: utcDay(2026, time.March, 1), To: utcDay(2026, time.March, 31)}
	wantLeft := tc.wantPeriodLimit - tc.postSpend
	wantOver := tc.postSpend > tc.wantPeriodLimit

	// 1. Budgets page and totals.
	pg, err := bAPI.Page(ctx, marView)
	if err != nil {
		t.Fatalf("Budgets.Page: %v", err)
	}
	idx := slices.IndexFunc(pg.Budgets, func(l budgets.Line) bool { return l.ID == "b-food" })
	if idx < 0 {
		t.Fatalf("Budgets.Page missing b-food: %+v", pg.Budgets)
	}
	line := pg.Budgets[idx]
	if line.Base.Amount != tc.wantPeriodLimit || line.Limit.Amount != tc.wantPeriodLimit {
		t.Errorf("Page line Base=%d Limit=%d, want %d", line.Base.Amount, line.Limit.Amount, tc.wantPeriodLimit)
	}
	if line.Spent.Amount != tc.postSpend || line.Left.Amount != wantLeft {
		t.Errorf("Page line Spent=%d Left=%d, want %d / %d", line.Spent.Amount, line.Left.Amount, tc.postSpend, wantLeft)
	}
	wantTotalPlan := tc.wantMonthPlan + 1_000_000
	if pg.Planned.Amount.Amount != wantTotalPlan {
		t.Errorf("Page.Planned=%d, want %d (food %d + buffer 1000000)", pg.Planned.Amount.Amount, wantTotalPlan, tc.wantMonthPlan)
	}
	if pg.Spent.Amount.Amount != tc.postSpend || pg.Unbudgeted.Amount.Amount != tc.preSpend {
		t.Errorf("Page.Spent=%d Unbudgeted=%d, want %d / %d", pg.Spent.Amount.Amount, pg.Unbudgeted.Amount.Amount, tc.postSpend, tc.preSpend)
	}
	if pg.Whole == nil || pg.Whole.Limit.Amount.Amount != wantTotalPlan || pg.Whole.Spent.Amount.Amount != tc.postSpend {
		t.Errorf("Page.Whole=%+v, want limit=%d spent=%d", pg.Whole, wantTotalPlan, tc.postSpend)
	}

	// 2. Year plan.
	yr, err := bAPI.Year(ctx, 2026, "")
	if err != nil {
		t.Fatalf("Budgets.Year: %v", err)
	}
	yIdx := slices.IndexFunc(yr.Budgets, func(l budgets.YearLine) bool { return l.ID == "b-food" })
	if yIdx < 0 {
		t.Fatalf("Budgets.Year missing b-food")
	}
	yRow := yr.Budgets[yIdx]
	if yRow.Months[0].Planned.Amount != 0 || yRow.Months[1].Planned.Amount != 0 {
		t.Errorf("Year Jan/Feb planned=%d/%d, want 0/0", yRow.Months[0].Planned.Amount, yRow.Months[1].Planned.Amount)
	}
	marCell := yRow.Months[2]
	if marCell.Planned.Amount != tc.wantMonthPlan || marCell.Spent.Amount != tc.postSpend {
		t.Errorf("Year March Planned=%d Spent=%d, want %d / %d", marCell.Planned.Amount, marCell.Spent.Amount, tc.wantMonthPlan, tc.postSpend)
	}

	// 3. MonthPlan / "Plan everything" (Proposal).
	prop, err := bAPI.Proposal(ctx, budgets.PlanAsk{Day: utcDay(2026, time.March, 1), Start: budgets.StartNow})
	if err != nil {
		t.Fatalf("Budgets.Proposal: %v", err)
	}
	pIdx := slices.IndexFunc(prop.Rows, func(r budgets.ProposalRow) bool { return r.ID == "b-food" })
	if pIdx < 0 {
		t.Fatalf("Proposal missing b-food")
	}
	if prop.Rows[pIdx].Current.Amount != tc.limit {
		t.Errorf("Proposal Current=%d, want standing limit %d", prop.Rows[pIdx].Current.Amount, tc.limit)
	}
	if prop.Total.Amount.Amount != wantTotalPlan {
		t.Errorf("Proposal Total=%d, want %d (matches Page.Planned)", prop.Total.Amount.Amount, wantTotalPlan)
	}

	// 4. Covering (CoverOffer).
	offer, err := bAPI.CoverOffer(ctx, budgets.CoverAsk{Day: tc.now})
	if err != nil {
		t.Fatalf("Budgets.CoverOffer: %v", err)
	}
	if wantOver {
		wantNeed := tc.postSpend - tc.wantPeriodLimit
		if offer.Total.Amount.Amount != wantNeed || offer.Short.Amount.Amount != 0 {
			t.Errorf("CoverOffer Total=%d Short=%d, want %d / 0", offer.Total.Amount.Amount, offer.Short.Amount.Amount, wantNeed)
		}
	} else if len(offer.Moves) != 0 {
		t.Errorf("CoverOffer unexpectedly offered moves when under limit: %+v", offer.Moves)
	}

	// 5. Closing (when the budget's opening period ends by April 1: monthly, quarterly, or weekly ending <= Apr 1).
	pStart, pEnd := budgeting.PeriodRange(tc.period, tc.effectiveFrom, time.Sunday)
	if !pEnd.After(utcDay(2026, time.April, 1)) && tc.period == domain.PeriodMonthly {
		cl, err := bAPI.Closing(ctx, utcDay(2026, time.March, 1), "")
		if err != nil {
			t.Fatalf("Budgets.Closing: %v", err)
		}
		if wantOver {
			if len(cl.Over) != 1 || cl.Over[0].ID != "b-food" || cl.Over[0].Amount.Amount != -wantLeft {
				t.Errorf("Closing.Over=%+v, want b-food over by %d", cl.Over, -wantLeft)
			}
		} else if len(cl.Over) != 0 {
			t.Errorf("Closing.Over=%+v, want empty when under limit", cl.Over)
		}
	}

	// 6. Why over.
	why, err := bAPI.Why(ctx, "b-food", tc.now)
	if err != nil {
		t.Fatalf("Budgets.Why: %v", err)
	}
	if why.Line.Limit.Amount != tc.wantPeriodLimit || why.Line.Spent.Amount != tc.postSpend || why.Payments != 1 {
		t.Errorf("Why Limit=%d Spent=%d Payments=%d, want %d / %d / 1", why.Line.Limit.Amount, why.Line.Spent.Amount, why.Payments, tc.wantPeriodLimit, tc.postSpend)
	}
	if wantOver && why.By.Amount != -wantLeft {
		t.Errorf("Why.By=%d, want %d", why.By.Amount, -wantLeft)
	}
	if !wantOver && why.Reason != "" && why.Reason != budgets.TooFast {
		t.Errorf("Why under limit had unexpected reason %q by %d", why.Reason, why.By.Amount)
	}

	// 7. Home (Dashboard TileBudgets).
	home, err := dAPI.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileBudgets: nil}})
	if err != nil {
		t.Fatalf("Dashboard.Page: %v", err)
	}
	hIdx := slices.IndexFunc(home.Tiles.Budgets.Rows, func(r dashboard.BudgetRow) bool { return r.ID == "b-food" })
	if hIdx < 0 {
		t.Fatalf("Home missing b-food: %+v", home.Tiles.Budgets.Rows)
	}
	hRow := home.Tiles.Budgets.Rows[hIdx]
	if hRow.Limit.Amount != tc.wantPeriodLimit || hRow.Spent.Amount != tc.postSpend {
		t.Errorf("Home Limit=%d Spent=%d, want %d / %d", hRow.Limit.Amount, hRow.Spent.Amount, tc.wantPeriodLimit, tc.postSpend)
	}
	if wantOver && hRow.Lacking.Amount != -wantLeft || !wantOver && hRow.Lacking.Amount != 0 {
		t.Errorf("Home Lacking=%d, want over=%t (%d)", hRow.Lacking.Amount, wantOver, max(-wantLeft, 0))
	}

	// 8. Reports (reportview.BuildBudgetVariance + BuildBudgetAdherence).
	checkReportsAgree(t, f, b, tc)

	// 9. Assistant.
	facts, err := aAPI.Answer(ctx, "How is the food budget?")
	if err != nil || len(facts) == 0 {
		t.Fatalf("Assistant.Answer: facts=%+v err=%v", facts, err)
	}
	wantKind, wantAmt := assistant.SayBudget, wantLeft
	if wantOver {
		wantKind, wantAmt = assistant.SayBudgetOver, -wantLeft
	}
	if facts[0].Kind != wantKind || facts[0].Amount.Amount != wantAmt {
		t.Errorf("Assistant fact=%+v, want kind=%q amount=%d", facts[0], wantKind, wantAmt)
	}

	// 10. Carry-over into the next full period when Rollover is enabled.
	if tc.rollover {
		checkNextPeriodCarry(t, f, bAPI, dAPI, aAPI, tc, pStart, pEnd, wantLeft)
	}
}

func checkReportsAgree(t *testing.T, f *kerneltest.Fixture, b domain.Budget, tc midPeriodCase) {
	t.Helper()
	var txns []domain.Transaction
	var cats []domain.Category
	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		var err error
		if txns, err = kernel.List(r, kernel.Transactions); err != nil {
			return struct{}{}, err
		}
		cats, err = kernel.List(r, kernel.Categories)
		return struct{}{}, err
	}); err != nil {
		t.Fatal(err)
	}
	ledger := budgeting.NewNettedLedger(txns, nil)
	rates := currency.Rates{Base: "USD"}
	mStart, mEnd := utcDay(2026, time.March, 1), utcDay(2026, time.April, 1)
	bv := reportview.BuildBudgetVariance([]domain.Budget{b}, ledger, cats, mStart, mEnd, rates, "Uncategorized")
	if len(bv.Report.Rows) != 1 {
		t.Fatalf("Report BuildBudgetVariance rows=%d, want 1", len(bv.Report.Rows))
	}
	vr := bv.Report.Rows[0]
	if vr.LimitMinor != tc.wantMonthPlan || vr.SpentMinor != tc.postSpend {
		t.Errorf("Report Variance Limit=%d Spent=%d, want %d / %d", vr.LimitMinor, vr.SpentMinor, tc.wantMonthPlan, tc.postSpend)
	}
	bounds := []time.Time{utcDay(2026, time.February, 1), mStart, mEnd}
	adh, err := reportview.BuildBudgetAdherence([]domain.Budget{b}, ledger, bounds, rates)
	if err != nil || len(adh.Rows) != 1 {
		t.Fatalf("Report BuildBudgetAdherence rows=%d err=%v", len(adh.Rows), err)
	}
	if tc.period == domain.PeriodMonthly {
		feb, mar := adh.Rows[0].Months[0], adh.Rows[0].Months[1]
		if feb.Spent != 0 || feb.State != reportview.AdherenceQuiet {
			t.Errorf("Report Adherence Feb=%+v, want 0/quiet", feb)
		}
		if mar.Spent != tc.postSpend {
			t.Errorf("Report Adherence Mar Spent=%d, want %d", mar.Spent, tc.postSpend)
		}
	} else {
		if adh.Rows[0].AnnualLimit != tc.wantMonthPlan || adh.Rows[0].AnnualSpent != tc.postSpend {
			t.Errorf("Report Adherence Annual=%d/%d, want %d/%d", adh.Rows[0].AnnualLimit, adh.Rows[0].AnnualSpent, tc.wantMonthPlan, tc.postSpend)
		}
	}
}

func checkNextPeriodCarry(t *testing.T, f *kerneltest.Fixture, bAPI budgets.API, dAPI dashboard.API, aAPI assistant.API, tc midPeriodCase, _, pEnd time.Time, wantCarry int64) {
	t.Helper()
	nextDay := pEnd
	f.Clock.Set(nextDay.Add(12 * time.Hour))
	ctx := t.Context()
	nextMonth := dateutil.MonthStart(nextDay)
	nextView := budgets.View{From: nextMonth, To: dateutil.AddMonths(nextMonth, 1).AddDate(0, 0, -1)}
	wantNextLimit := tc.limit + wantCarry

	pg, err := bAPI.Page(ctx, nextView)
	if err != nil {
		t.Fatalf("next-period Budgets.Page: %v", err)
	}
	idx := slices.IndexFunc(pg.Budgets, func(l budgets.Line) bool { return l.ID == "b-food" })
	if idx < 0 {
		t.Fatalf("next-period Page missing b-food")
	}
	l := pg.Budgets[idx]
	if l.Base.Amount != tc.limit || l.CarriedIn.Amount != wantCarry || l.Limit.Amount != wantNextLimit {
		t.Errorf("next-period Page Base=%d Carry=%d Limit=%d, want %d / %d / %d",
			l.Base.Amount, l.CarriedIn.Amount, l.Limit.Amount, tc.limit, wantCarry, wantNextLimit)
	}

	home, err := dAPI.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileBudgets: nil}})
	if err != nil {
		t.Fatalf("next-period Dashboard.Page: %v", err)
	}
	hIdx := slices.IndexFunc(home.Tiles.Budgets.Rows, func(r dashboard.BudgetRow) bool { return r.ID == "b-food" })
	if hIdx < 0 || home.Tiles.Budgets.Rows[hIdx].Limit.Amount != wantNextLimit {
		t.Errorf("next-period Home Limit mismatch: %+v, want %d", home.Tiles.Budgets.Rows, wantNextLimit)
	}

	facts, err := aAPI.Answer(ctx, "How is the food budget?")
	if err != nil || len(facts) == 0 {
		t.Fatalf("next-period Assistant: %+v, %v", facts, err)
	}
	if wantNextLimit >= 0 && (facts[0].Kind != assistant.SayBudget || facts[0].Amount.Amount != wantNextLimit) {
		t.Errorf("next-period Assistant=%+v, want SayBudget %d", facts[0], wantNextLimit)
	}
}
