// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestMovesSpreadRaiseMatchTheProvedModel compares AdjustPreview/AdjustAll, SpreadSavings,
// Raise, Release, and Proposal (planner.within) against formal/lean/CashFlux/BudgetMoves.lean
// via budget-moves-adjust.tsv (kinds 0, 1, 2, 3, 4).
func TestMovesSpreadRaiseMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budget-moves-adjust.tsv")
	counts := [5]int{}
	for idx, line := range lines {
		v := parseVectorInts(t, idx+1, line)
		switch v[0] {
		case 0:
			counts[0]++
			checkKernelAdjustVector(t, idx+1, v)
		case 1:
			counts[1]++
			checkSpreadSavingsVector(t, idx+1, v)
		case 2:
			counts[2]++
			checkRaiseVector(t, idx+1, v)
		case 3:
			counts[3]++
			checkReleaseVector(t, idx+1, v)
		case 4:
			counts[4]++
			checkProposalWithinVector(t, idx+1, v)
		}
	}
	if counts[0] < 45 || counts[1] < 35 || counts[2] < 7 || counts[3] < 7 || counts[4] < 40 {
		t.Fatalf("insufficient adjust vectors checked: %v", counts)
	}
}

func checkKernelAdjustVector(t *testing.T, row int, v []int64) {
	t.Helper()
	h, forGood := int(v[1]), v[2] == 1
	p0, c0, base0, ov0, trk0 := modelPeriod(t, v[3]), modelCurrency(t, v[4]), v[5], v[6], v[7] == 1
	p1, c1, base1, ov1, trk1 := modelPeriod(t, v[8]), modelCurrency(t, v[9]), v[10], v[11], v[12] == 1
	wantOK, wantLines, wantHasTot, wantBefore, wantAfter := v[13] == 1, int(v[14]), v[15] == 1, v[16], v[17]

	f := kerneltest.New(t)
	seedModelRates(t, f)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "c0", Name: "C0", Kind: domain.KindExpense},
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
	)
	b0 := domain.Budget{ID: "b0", Name: "B0", CategoryID: "c0", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: p0, Limit: money.New(base0, c0), TrackingOnly: trk0}
	b1 := domain.Budget{ID: "b1", Name: "B1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: p1, Limit: money.New(base1, c1), TrackingOnly: trk1}
	if ov0 != 0 {
		b0.PeriodBoosts = map[string]int64{periodKey(p0): ov0}
	}
	if ov1 != 0 {
		b1.PeriodBoosts = map[string]int64{periodKey(p1): ov1}
	}
	kerneltest.Seed(t, f, kernel.Budgets, b0, b1)
	api := budgets.New(f.Kernel)
	adj := budgets.Adjustment{Hundredths: h, ForGood: forGood}
	prev, err := api.AdjustPreview(t.Context(), adj)
	if !wantOK {
		if err == nil {
			t.Fatalf("row %d: AdjustPreview expected error for h=%d, got %+v", row, h, prev)
		}
		return
	}
	if err != nil {
		t.Fatalf("row %d: AdjustPreview unexpected err: %v", row, err)
	}
	if len(prev.Changes) != wantLines {
		t.Fatalf("row %d: preview changes=%d, want %d", row, len(prev.Changes), wantLines)
	}
	if wantHasTot && (prev.Before == nil || prev.After == nil || prev.Before.Amount != wantBefore || prev.After.Amount != wantAfter) {
		t.Fatalf("row %d: preview total=(%v -> %v), want (%d -> %d)", row, prev.Before, prev.After, wantBefore, wantAfter)
	}
	if !wantHasTot && (prev.Before != nil || prev.After != nil) {
		t.Fatalf("row %d: expected nil combined total, got (%v -> %v)", row, prev.Before, prev.After)
	}
	verifyAdjustSaveAndUndo(t, row, f, api, adj, prev, wantLines, wantHasTot, wantAfter, forGood)
}

func verifyAdjustSaveAndUndo(t *testing.T, row int, f *kerneltest.Fixture, api budgets.API, adj budgets.Adjustment, prev budgets.AdjustPreview, wantLines int, wantHasTot bool, wantAfter int64, forGood bool) {
	t.Helper()
	if wantLines == 0 {
		return
	}
	adj.Stamps = prev.Stamps
	res, err := api.AdjustAll(t.Context(), adj)
	if err != nil {
		t.Fatalf("row %d: AdjustAll failed: %v", row, err)
	}
	if res.Budgets != wantLines {
		t.Fatalf("row %d: AdjustAll changed %d, want %d", row, res.Budgets, wantLines)
	}
	if wantHasTot {
		var savedSum int64
		for _, l := range prev.Changes {
			gotLim := line(t, page(t, api, budgets.View{}), l.ID).Limit.Amount
			if forGood {
				savedSum += form(t, api, l.ID, time.Time{}).Amount.Amount
			} else {
				savedSum += gotLim
			}
		}
		if savedSum != wantAfter {
			t.Fatalf("row %d: AdjustAll saved sum=%d, preview showed %d", row, savedSum, wantAfter)
		}
	}
	if _, err := f.Undo(t.Context(), res.Receipt); err != nil {
		t.Fatalf("row %d: Undo AdjustAll failed: %v", row, err)
	}
}

func periodKey(p domain.Period) string {
	if p == domain.PeriodWeekly {
		return "2026-03-15"
	}
	return "2026-03-01"
}

func checkSpreadSavingsVector(t *testing.T, row int, v []int64) {
	t.Helper()
	amt := v[1]
	c0, p0, c1, p1, c2, p2 := modelCurrency(t, v[2]), v[3], modelCurrency(t, v[4]), v[5], modelCurrency(t, v[6]), v[7]
	wantOK, wantDropped, wantA0, wantA1, wantA2 := v[8] == 1, int(v[9]), v[10], v[11], v[12]

	f := kerneltest.New(t)
	seedModelRates(t, f)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "a0", Name: "A0", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: c0, OwnerID: budgets.Shared, MonthlySavings: money.New(p0, c0)},
		domain.Account{ID: "a1", Name: "A1", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: c1, OwnerID: budgets.Shared, MonthlySavings: money.New(p1, c1)},
		domain.Account{ID: "a2", Name: "A2", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: c2, OwnerID: budgets.Shared, MonthlySavings: money.New(p2, c2)},
	)
	api := budgets.New(f.Kernel)
	rec, err := api.SpreadSavings(t.Context(), budgets.Spread{
		Amount: usd(amt),
		Accounts: []budgets.MonthlySavings{
			{AccountID: "a0", Amount: money.New(p0, c0)},
			{AccountID: "a1", Amount: money.New(p1, c1)},
			{AccountID: "a2", Amount: money.New(p2, c2)},
		},
	})
	if !wantOK {
		if err == nil {
			t.Fatalf("row %d: SpreadSavings expected refusal, succeeded", row)
		}
		return
	}
	if err != nil {
		t.Fatalf("row %d: SpreadSavings err: %v", row, err)
	}
	if len(rec.Notices) != wantDropped {
		t.Fatalf("row %d: notices=%d (%+v), want %d", row, len(rec.Notices), rec.Notices, wantDropped)
	}
	got := map[string]int64{}
	for _, a := range kerneltest.All(t, f, kernel.Accounts) {
		got[a.ID] = a.MonthlySavings.Amount
	}
	if got["a0"] != p0+wantA0 || got["a1"] != p1+wantA1 || got["a2"] != p2+wantA2 {
		t.Fatalf("row %d: accounts=(%d,%d,%d), want (%d,%d,%d)", row, got["a0"], got["a1"], got["a2"], p0+wantA0, p1+wantA1, p2+wantA2)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatalf("row %d: Undo SpreadSavings: %v", row, err)
	}
}

func checkRaiseVector(t *testing.T, row int, v []int64) {
	t.Helper()
	base, boost, topup, byAmt, forGood := v[1], v[2], v[3], v[4], v[5] == 1
	wantOK, wantBase, wantBoost := v[6] == 1, v[7], v[8]

	b := limit("food", base)
	if boost != 0 {
		b.PeriodBoosts = map[string]int64{"2026-03-01": boost}
	}
	if topup != 0 {
		b.PeriodTopups = map[string]int64{"2026-03-01": topup}
	}
	f, api := small(t, b)
	rec, err := api.Raise(t.Context(), budgets.Raise{
		ID: "food", Stamp: form(t, api, "food", time.Time{}).Stamp, Amount: usd(byAmt), ForGood: forGood,
	})
	if !wantOK {
		if err == nil {
			t.Fatalf("row %d: Raise expected error, succeeded", row)
		}
		return
	}
	if err != nil {
		t.Fatalf("row %d: Raise unexpected err: %v", row, err)
	}
	after := stored(t, f, "food")
	if after.Limit.Amount != wantBase || after.PeriodBoosts["2026-03-01"] != wantBoost {
		t.Fatalf("row %d: after Raise=(base=%d boost=%d), want (%d, %d)", row, after.Limit.Amount, after.PeriodBoosts["2026-03-01"], wantBase, wantBoost)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatalf("row %d: Undo Raise: %v", row, err)
	}
	undone := stored(t, f, "food")
	if undone.Limit.Amount != base || undone.PeriodBoosts["2026-03-01"] != boost {
		t.Fatalf("row %d: Undo Raise did not restore", row)
	}
}

func checkReleaseVector(t *testing.T, row int, v []int64) {
	t.Helper()
	lim, spent, pbt := v[1], v[2], v[3]
	isSav, trk, ended := v[4] == 1, v[5] == 1, v[6] == 1
	wantOK, wantNewLim := v[7] == 1, v[8]

	b := limit("food", lim)
	if isSav {
		b.Direction = domain.DirectionSave
	}
	b.TrackingOnly = trk
	f, api := small(t, b)
	day := date(time.March, 18)
	if ended {
		day = date(time.February, 15)
	}
	if spent > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, spend("tx-s", "food", day, spent))
	}
	if pbt > 0 {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
			ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
			LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: budgets.Shared,
		})
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "r-loan", Label: "Loan", Amount: usd(-pbt), Cadence: domain.CadenceMonthly,
			NextDue: day, AccountID: "checking", CategoryID: "food", Autopost: true,
		})
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "t-lo", AccountID: "checking", TransferAccountID: "loan", Date: day, Desc: "Loan", Amount: usd(-pbt), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "t-li", AccountID: "loan", TransferAccountID: "checking", Date: day, Desc: "Loan", Amount: usd(pbt), Source: domain.TxnSourceRecurring},
		)
	}
	rec, err := api.Release(t.Context(), "food", form(t, api, "food", day).Stamp, day)
	if !wantOK {
		if err == nil {
			t.Fatalf("row %d: Release expected error, succeeded", row)
		}
		return
	}
	if err != nil {
		t.Fatalf("row %d: Release unexpected err: %v", row, err)
	}
	if got := line(t, page(t, api, monthView(time.March, "")), "food").Limit.Amount; got != wantNewLim {
		t.Fatalf("row %d: after Release limit=%d, want %d", row, got, wantNewLim)
	}
	if _, err := f.Undo(t.Context(), rec); err != nil {
		t.Fatalf("row %d: Undo Release: %v", row, err)
	}
}

func checkProposalWithinVector(t *testing.T, row int, v []int64) {
	t.Helper()
	period, cur := modelPeriod(t, v[1]), modelCurrency(t, v[2])
	monthlyBase, wantOwn, wantBack := v[3], v[4], v[5]

	f := kerneltest.New(t)
	day := date(time.January, 1)
	if period == domain.PeriodWeekly || period == domain.PeriodBiweekly {
		day = date(time.November, 1) // A period begins on it, so a new amount holds for the whole month, as in the model.
	}
	f.Clock.Set(day)
	seedModelRates(t, f)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense})
	// Seed a very large budget so capping at Max=monthlyBase exercises planner.within directly.
	bigAmt := int64(10_000_000_000)
	b := domain.Budget{
		ID: "b1", Name: "B1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: period, Limit: money.New(bigAmt, cur),
	}
	kerneltest.Seed(t, f, kernel.Budgets, b)
	api := budgets.New(f.Kernel)
	maxMoney := usd(monthlyBase)
	prop := propose(t, api, budgets.PlanAsk{Day: day, Start: budgets.StartNow, Max: &maxMoney})
	if len(prop.Rows) != 1 {
		t.Fatalf("row %d: expected 1 proposal row, got %+v", row, prop.Rows)
	}
	gotOwn := prop.Rows[0].Amount.Amount
	if gotOwn != wantOwn {
		t.Fatalf("row %d (%s %s max=%d): proposed=%d, want %d (total=%v)", row, period, cur, monthlyBase, gotOwn, wantOwn, prop.Total)
	}
	if prop.Total.Amount.Amount != wantBack || prop.Total.Amount.Amount > monthlyBase {
		t.Fatalf("row %d (%s %s max=%d): monthly base=%d, want %d (<= %d)", row, period, cur, monthlyBase, prop.Total.Amount.Amount, wantBack, monthlyBase)
	}
}

// TestYearPlanAndAverageSpentMatchTheProvedModel compares budgets.API.Year and budgets.API.Why
// (EarlierAverage) against formal/lean/CashFlux/BudgetMoves.lean via budget-moves-annual.tsv
// (kind 1) and budget-moves-explain.tsv (kind 3).
func TestYearPlanAndAverageSpentMatchTheProvedModel(t *testing.T) {
	for idx, line := range leanvectors.Lines(t, "budget-moves-annual.tsv") {
		v := parseVectorInts(t, idx+1, line)
		if v[0] != 1 {
			continue
		}
		checkKernelYearVector(t, idx+1, v)
	}
	for idx, line := range leanvectors.Lines(t, "budget-moves-explain.tsv") {
		v := parseVectorInts(t, idx+1, line)
		switch v[0] {
		case 3:
			checkAverageSpentVector(t, idx+1, v)
		case 6:
			checkPagePaidByTransferVector(t, idx+1, v)
		}
	}
}

func checkPagePaidByTransferVector(t *testing.T, row int, v []int64) {
	t.Helper()
	lim, spent, pbt := v[1], v[2], v[3]
	wantLeft, wantOver, wantOverBy := v[4], v[5] == 1, v[6]

	f, api := small(t, limit("food", lim))
	if pbt > 0 {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
			ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
			LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OwnerID: budgets.Shared,
		})
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "r-loan", Label: "Loan", Amount: usd(-pbt), Cadence: domain.CadenceMonthly,
			NextDue: date(time.March, 15), AccountID: "checking", CategoryID: "food", Autopost: true,
		})
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "t-lo", AccountID: "checking", TransferAccountID: "loan", Date: date(time.March, 15), Desc: "Loan", Amount: usd(-pbt), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "t-li", AccountID: "loan", TransferAccountID: "checking", Date: date(time.March, 15), Desc: "Loan", Amount: usd(pbt), Source: domain.TxnSourceRecurring},
		)
		billsPaid(t, f)
	}
	if spent > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, spend("tx-s", "food", date(time.March, 16), spent))
	}
	l := line(t, page(t, api, monthView(time.March, "")), "food")
	if wantOver {
		if l.Standing != budgets.OverLimit || l.By != usd(wantOverBy) {
			t.Fatalf("row %d: page=(%s, by=%v), want OverLimit by %d", row, l.Standing, l.By, wantOverBy)
		}
		return
	}
	trulyLeft, err := budgeting.PeriodLeft(l.Left, l.PaidByTransfer)
	if err != nil {
		t.Fatalf("row %d: PeriodLeft: %v", row, err)
	}
	if l.Standing == budgets.OverLimit || trulyLeft != usd(wantLeft) || l.Free != usd(wantLeft) {
		t.Fatalf("row %d: page=(%s, trulyLeft=%v, free=%v), want left=%d", row, l.Standing, trulyLeft, l.Free, wantLeft)
	}
}

func checkKernelYearVector(t *testing.T, row int, v []int64) {
	t.Helper()
	gridYear, nowYear, nowMonth := int(v[1]), int(v[2]), time.Month(v[3]+1)
	lim0, lim1, savLim := v[4], v[5], v[6]
	sharedSpend, onlySpend0, wantPlan, wantActual, wantFM := v[7], v[8], v[9], v[10], int(v[11])

	f := kerneltest.New(t)
	f.Clock.Set(time.Date(nowYear, nowMonth, 15, 0, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "shared", Name: "Shared", Kind: domain.KindExpense},
		domain.Category{ID: "only0", Name: "Only0", Kind: domain.KindExpense},
		domain.Category{ID: "sav", Name: "Sav", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared})
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b0", Name: "B0", CategoryID: "shared", CategoryIDs: []string{"shared", "only0"}, OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(lim0)},
		domain.Budget{ID: "b1", Name: "B1", CategoryID: "shared", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(lim1)},
		domain.Budget{ID: "bsav", Name: "Sav", CategoryID: "sav", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: usd(savLim)},
	)
	if sharedSpend > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, spend("t1", "shared", time.Date(gridYear, 2, 10, 0, 0, 0, 0, time.UTC), sharedSpend))
	}
	if onlySpend0 > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, spend("t2", "only0", time.Date(gridYear, 2, 11, 0, 0, 0, 0, time.UTC), onlySpend0))
	}
	api := budgets.New(f.Kernel)
	yr, err := api.Year(t.Context(), gridYear, "")
	if err != nil {
		t.Fatalf("row %d: Year(%d) err: %v", row, gridYear, err)
	}
	if yr.Ahead != wantFM || yr.Planned.Amount != wantPlan || yr.Spent.Amount != wantActual {
		t.Fatalf("row %d: Year=(ahead=%d plan=%d spent=%d), want (%d, %d, %d)",
			row, yr.Ahead, yr.Planned.Amount, yr.Spent.Amount, wantFM, wantPlan, wantActual)
	}
	var monthPlanSum, monthSpentSum int64
	for m := 0; m < 12; m++ {
		monthPlanSum += yr.Months[m].Planned.Amount
		monthSpentSum += yr.Months[m].Spent.Amount
	}
	if monthPlanSum != yr.Planned.Amount || monthSpentSum != yr.Spent.Amount {
		t.Fatalf("row %d: monthly totals (%d, %d) != year totals (%d, %d)",
			row, monthPlanSum, monthSpentSum, yr.Planned.Amount, yr.Spent.Amount)
	}
}

func checkAverageSpentVector(t *testing.T, row int, v []int64) {
	t.Helper()
	n := int(v[1])
	wantSome, wantAvg := v[6] == 1, v[7]

	f, api := small(t, limit("food", 100000))
	// Anchor Why in June 2026 so up to 4 prior months (Feb..May) have spend.
	f.Clock.Set(date(time.June, 15))
	for i := 0; i < n; i++ {
		m := time.May - time.Month(i)
		kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprintf("p%d", i), "food", date(m, 10), v[2+i]))
	}
	w, err := api.Why(t.Context(), "food", date(time.June, 15))
	if err != nil {
		t.Fatalf("row %d: Why err: %v", row, err)
	}
	if !wantSome {
		if w.EarlierAverage != nil {
			t.Fatalf("row %d: expected nil EarlierAverage, got %v", row, w.EarlierAverage)
		}
		return
	}
	if w.EarlierAverage == nil || w.EarlierAverage.Amount != wantAvg {
		t.Fatalf("row %d: EarlierAverage = %v, want %d", row, w.EarlierAverage, wantAvg)
	}
}
