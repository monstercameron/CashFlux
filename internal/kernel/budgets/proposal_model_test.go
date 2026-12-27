// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestBudgetsProposalMatchProvedModel compares budgets.API.Proposal (StartNow, StartSplit,
// Max ceiling, RestID, fixed/kept rows, missing rates, and deleted income categories) against
// formal/lean/CashFlux/BudgetsProposal.lean via formal/lean/vectors/budgets-proposal.tsv.
func TestBudgetsProposalMatchProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budgets-proposal.tsv")
	if len(lines) < 130 {
		t.Fatalf("budgets-proposal.tsv has only %d lines, want >= 130", len(lines))
	}
	for idx, line := range lines {
		fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
		v := make([]int64, len(fields))
		for j, s := range fields {
			var err error
			v[j], err = strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", idx+1, j, err)
			}
		}
		switch v[0] {
		case 0:
			checkProposeVector(t, idx+1, v)
		case 1:
			checkSplitVector(t, idx+1, v)
		default:
			t.Fatalf("line %d: unknown kind %d", idx+1, v[0])
		}
	}
}

func checkProposeVector(t *testing.T, row int, v []int64) {
	t.Helper()
	inc, incMiss, incGone, acct := v[1], v[2] == 1, v[3] == 1, v[4]
	hasMax, maxLim := v[5] == 1, v[6]
	b0Amt, b0Kept, b0Miss, b1Amt, b2Amt, restB2 := v[7], v[8] == 1, v[9] == 1, v[10], v[11], v[12] == 1
	wantFixed, wantTotal, wantNoRoom := v[13], v[14], v[15] == 1
	wantTakesRest, wantRestAmt, wantHasU, wantU := v[16] == 1, v[17], v[18] == 1, v[19]
	baseCur := budgetVectorCurrency(t, v[20])
	amt := func(n int64) money.Money { return money.New(n, baseCur) }

	f := kerneltest.New(t)
	setBaseCurrency(t, f, baseCur)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "c0", Name: "C0", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "carry-cat", Name: "Carry", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: baseCur, OwnerID: budgets.Shared},
		domain.Account{ID: "pln", Name: "Zloty", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "PLN", OwnerID: budgets.Shared},
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: baseCur, OwnerID: budgets.Shared, MonthlySavings: amt(acct)},
	)
	b0Cur := baseCur
	if b0Miss {
		b0Cur = "PLN"
	}
	bs := []domain.Budget{
		{ID: "b0", Name: "b0", CategoryID: "c0", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(b0Amt, b0Cur), LimitHistory: map[string]int64{"2026-02-01": 0, "2026-03-01": b0Amt}},
		{ID: "b1", Name: "b1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amt(b1Amt), LimitHistory: map[string]int64{"2026-02-01": 0, "2026-03-01": b1Amt}},
	}
	if b2Amt > 0 {
		bs = append(bs, domain.Budget{ID: "b2", Name: "b2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: amt(b2Amt), LimitHistory: map[string]int64{"2026-02-01": 0, "2026-03-01": b2Amt}})
	}
	var txns []domain.Transaction
	switch {
	case incGone:
		// All chosen income categories are deleted (Income=0), while pooled rollover provides inc.
		if inc > 0 {
			bs = append(bs, domain.Budget{
				ID: "carry-src", Name: "carry-src", CategoryID: "carry-cat", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
				Period: domain.PeriodMonthly, Limit: amt(1),
				LimitHistory: map[string]int64{"2026-02-01": inc, "2026-03-01": 0},
			})
		}
		savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"categories","budgetIncomeCategoryIDs":["deleted-cat"],"budgetIncomeAvgMonths":1,"budgetRolloverLeftover":%t}`, inc > 0))
	case incMiss:
		savePrefs(t, f, `{"budgetIncomeMode":"all","budgetIncomeAvgMonths":1}`)
		if inc > 0 {
			txns = append(txns, domain.Transaction{ID: "feb-inc", AccountID: "chk", CategoryID: "salary", Date: date(time.February, 5), Amount: amt(inc)})
		}
		txns = append(txns, domain.Transaction{ID: "feb-pln", AccountID: "pln", CategoryID: "salary", Date: date(time.February, 6), Amount: money.New(100, "PLN")})
	default:
		savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"fixed","monthlyIncomeMinor":%d}`, inc))
	}
	kerneltest.Seed(t, f, kernel.Budgets, bs...)
	if len(txns) > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, txns...)
	}

	ask := budgets.PlanAsk{Day: date(time.March, 1), Start: budgets.StartNow}
	if hasMax {
		ask.Max = ptr(amt(maxLim))
	}
	if b0Kept {
		ask.Kept = map[string]money.Money{"b0": money.New(b0Amt, b0Cur)}
	}
	if restB2 && b2Amt > 0 {
		ask.RestID = "b2"
	}

	got := propose(t, api, ask)
	if got.Fixed.Amount != amt(wantFixed) || got.Total.Amount != amt(wantTotal) || got.NoRoom != wantNoRoom {
		t.Fatalf("row %d (%s): got fixed=%v total=%v noRoom=%v, want %v %v %v",
			row, baseCur, got.Fixed.Amount, got.Total.Amount, got.NoRoom, amt(wantFixed), amt(wantTotal), wantNoRoom)
	}
	if (got.Unassigned != nil) != wantHasU || (got.Unassigned != nil && *got.Unassigned != amt(wantU)) {
		t.Fatalf("row %d (%s): Unassigned = %v, want has=%v val=%v", row, baseCur, got.Unassigned, wantHasU, amt(wantU))
	}
	// Verify parts add up to Total, and check RestID row.
	var rowSum int64
	var gotTakesRest bool
	var gotRestAmt int64
	for _, r := range got.Rows {
		if r.Included && len(r.Missing) == 0 {
			rowSum += r.Amount.Amount
		}
		if r.ID == "b2" {
			gotTakesRest = r.TakesRest
			gotRestAmt = r.Amount.Amount
		}
	}
	if got.Accounts.Amount.Amount+rowSum != got.Total.Amount.Amount {
		t.Fatalf("row %d (%s): accounts(%d) + rows(%d) != total(%d)", row, baseCur, got.Accounts.Amount.Amount, rowSum, got.Total.Amount.Amount)
	}
	if restB2 && b2Amt > 0 && (gotTakesRest != wantTakesRest || gotRestAmt != wantRestAmt) {
		t.Fatalf("row %d (%s): b2 takesRest=%v amt=%d, want %v %d", row, baseCur, gotTakesRest, gotRestAmt, wantTakesRest, wantRestAmt)
	}
}

func checkSplitVector(t *testing.T, row int, v []int64) {
	t.Helper()
	inc, acct, bN, bW, bS := v[1], v[2], v[3], v[4], v[5]
	wantN, wantW, wantS, wantTotal, wantU := v[6], v[7], v[8], v[9], v[10]
	baseCur := budgetVectorCurrency(t, v[11])
	amt := func(n int64) money.Money { return money.New(n, baseCur) }

	f := kerneltest.New(t)
	setBaseCurrency(t, f, baseCur)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "needs", Name: "Needs", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "wants", Name: "Wants", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "saving", Name: "Saving", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: baseCur, OwnerID: budgets.Shared, MonthlySavings: amt(acct)},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "bn", Name: "bn", CategoryID: "needs", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amt(bN)},
		domain.Budget{ID: "bw", Name: "bw", CategoryID: "wants", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amt(bW)},
		domain.Budget{ID: "bs", Name: "bs", CategoryID: "saving", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: amt(bS)},
	)
	savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"fixed","monthlyIncomeMinor":%d}`, inc))

	got := propose(t, api, budgets.PlanAsk{Day: date(time.March, 1), Start: budgets.StartSplit})
	byID := map[string]int64{}
	for _, r := range got.Rows {
		byID[r.ID] = r.Amount.Amount
	}
	if byID["bn"] != wantN || byID["bw"] != wantW || byID["bs"] != wantS {
		t.Fatalf("row %d (%s): split rows = (%d, %d, %d), want (%d, %d, %d)",
			row, baseCur, byID["bn"], byID["bw"], byID["bs"], wantN, wantW, wantS)
	}
	if got.Total.Amount != amt(wantTotal) || got.Unassigned == nil || *got.Unassigned != amt(wantU) {
		t.Fatalf("row %d (%s): total=%v unassigned=%v, want %v %v", row, baseCur, got.Total.Amount, got.Unassigned, amt(wantTotal), amt(wantU))
	}
	if got.Accounts.Amount.Amount+byID["bn"]+byID["bw"]+byID["bs"] != got.Total.Amount.Amount {
		t.Fatalf("row %d (%s): split parts do not add up to Total", row, baseCur)
	}
}
