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

// TestBudgetsTotalsMatchProvedModel compares budgets.API.Page (unassigned, Planned,
// Saved, CarriedIn, Income, and sub-month / whole-month window scaling) against the
// Lean model in formal/lean/CashFlux/BudgetsTotals.lean via budgets-totals.tsv.
func TestBudgetsTotalsMatchProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budgets-totals.tsv")
	if len(lines) < 200 {
		t.Fatalf("budgets-totals.tsv has only %d lines, want >= 200", len(lines))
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
			checkMonthlyTotalsVector(t, idx+1, v)
		case 1:
			checkScalingTotalsVector(t, idx+1, v)
		default:
			t.Fatalf("line %d: unknown kind %d", idx+1, v[0])
		}
	}
}

func checkMonthlyTotalsVector(t *testing.T, row int, v []int64) {
	t.Helper()
	inc, incMiss, gone := v[1], v[2] == 1, v[3] == 1
	car, carMiss := v[4], v[5] == 1
	b1Lim, b1Sav, b1Trk, b1Miss := v[6], v[7] == 1, v[8] == 1, v[9] == 1
	b2Lim, b2Sav, b2Trk, b2Miss := v[10], v[11] == 1, v[12] == 1, v[13] == 1
	acctSav := v[14]
	wantPlan, wantPlanMiss := v[15], v[16] == 1
	wantSav, wantSavMiss := v[17], v[18] == 1
	wantHasU, wantU := v[19] == 1, v[20]
	baseCur := budgetVectorCurrency(t, v[21])
	amt := func(n int64) money.Money { return money.New(n, baseCur) }

	f := kerneltest.New(t)
	setBaseCurrency(t, f, baseCur)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
		domain.Category{ID: "carry-cat", Name: "CarryCat", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: baseCur, OwnerID: budgets.Shared},
		domain.Account{ID: "pln", Name: "Zloty", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "PLN", OwnerID: budgets.Shared},
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: baseCur, OwnerID: budgets.Shared, MonthlySavings: amt(acctSav)},
	)
	makeBudget := func(id, cat string, lim int64, isSav, isTrk, isMiss bool) domain.Budget {
		cur := baseCur
		if isMiss {
			cur = "PLN"
		}
		dir := domain.DirectionSpend
		if isSav {
			dir = domain.DirectionSave
		}
		return domain.Budget{
			ID: id, Name: id, CategoryID: cat, OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Direction: dir, TrackingOnly: isTrk,
			Limit: money.New(lim, cur), LimitHistory: map[string]int64{"2026-02-01": 0, "2026-03-01": lim},
		}
	}
	var bs []domain.Budget
	if b1Lim > 0 {
		bs = append(bs, makeBudget("b1", "c1", b1Lim, b1Sav, b1Trk, b1Miss))
	}
	if b2Lim > 0 {
		bs = append(bs, makeBudget("b2", "c2", b2Lim, b2Sav, b2Trk, b2Miss))
	}
	var txns []domain.Transaction
	pooled := car > 0 || carMiss
	if pooled {
		bs = append(bs, domain.Budget{
			ID: "carry-src", Name: "carry-src", CategoryID: "carry-cat", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
			Period: domain.PeriodMonthly, Limit: amt(1),
			LimitHistory: map[string]int64{"2026-02-01": car, "2026-03-01": 0},
		})
		if carMiss {
			txns = append(txns, domain.Transaction{
				ID: "feb-pln", AccountID: "pln", CategoryID: "carry-cat",
				Date: date(time.February, 10), Amount: money.New(-500, "PLN"),
			})
		}
	}
	kerneltest.Seed(t, f, kernel.Budgets, bs...)

	switch {
	case gone:
		savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"categories","budgetIncomeCategoryIDs":["salary","deleted-cat"],"budgetIncomeAvgMonths":1,"budgetRolloverLeftover":%t}`, pooled))
		if inc > 0 {
			txns = append(txns, domain.Transaction{ID: "feb-inc", AccountID: "chk", CategoryID: "salary", Date: date(time.February, 1), Amount: amt(inc)})
		}
		if incMiss {
			txns = append(txns, domain.Transaction{ID: "feb-inc-pln", AccountID: "pln", CategoryID: "salary", Date: date(time.February, 1), Amount: money.New(100, "PLN")})
		}
	case incMiss:
		savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"all","budgetIncomeAvgMonths":1,"budgetRolloverLeftover":%t}`, pooled))
		if inc > 0 {
			txns = append(txns, domain.Transaction{ID: "feb-inc", AccountID: "chk", CategoryID: "salary", Date: date(time.February, 1), Amount: amt(inc)})
		}
		txns = append(txns, domain.Transaction{ID: "feb-inc-pln", AccountID: "pln", CategoryID: "salary", Date: date(time.February, 1), Amount: money.New(100, "PLN")})
	default:
		savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"fixed","monthlyIncomeMinor":%d,"budgetRolloverLeftover":%t}`, inc, pooled))
	}
	if len(txns) > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, txns...)
	}

	p := page(t, api, monthView(time.March, ""))
	if p.Planned.Amount != amt(wantPlan) || (!p.Planned.Complete()) != wantPlanMiss {
		t.Fatalf("row %d (%s): Planned = %+v, want amount=%v miss=%v", row, baseCur, p.Planned, amt(wantPlan), wantPlanMiss)
	}
	if p.Saved.Amount != amt(wantSav) || (!p.Saved.Complete()) != wantSavMiss {
		t.Fatalf("row %d (%s): Saved = %+v, want amount=%v miss=%v", row, baseCur, p.Saved, amt(wantSav), wantSavMiss)
	}
	// What a budget without an exchange rate left is not known either, as finishing the month says.
	carMiss = carMiss || pooled && (b1Lim > 0 && b1Miss && !b1Sav && !b1Trk || b2Lim > 0 && b2Miss && !b2Sav && !b2Trk)
	if (!p.CarriedIn.Complete()) != carMiss {
		t.Fatalf("row %d (%s): CarriedIn = %+v, want miss=%v", row, baseCur, p.CarriedIn, carMiss)
	}
	if !carMiss && p.CarriedIn.Amount != amt(car) {
		t.Fatalf("row %d (%s): CarriedIn = %+v, want amount=%v", row, baseCur, p.CarriedIn, amt(car))
	}
	if (p.Unassigned != nil) != wantHasU {
		t.Fatalf("row %d (%s): Unassigned = %v, want has=%v (val=%d) [inc=%+v car=%+v plan=%+v sav=%+v gone=%v]",
			row, baseCur, p.Unassigned, wantHasU, wantU, p.Income, p.CarriedIn, p.Planned, p.Saved, p.IncomeCategoriesGone)
	}
	if p.Unassigned != nil {
		if *p.Unassigned != amt(wantU) {
			t.Fatalf("row %d (%s): Unassigned = %v, want %v", row, baseCur, *p.Unassigned, amt(wantU))
		}
		if p.Income.Amount.Amount+p.CarriedIn.Amount.Amount != p.Planned.Amount.Amount+p.Saved.Amount.Amount+p.Unassigned.Amount {
			t.Fatalf("row %d (%s): conservation broken", row, baseCur)
		}
	}
}

func checkScalingTotalsVector(t *testing.T, row int, v []int64) {
	t.Helper()
	wkind, inc, b1, b2, acctSav := v[1], v[2], v[3], v[4], v[5]
	wantInc, wantPlan, wantSav, wantHasU, wantU := v[6], v[7], v[8], v[9] == 1, v[10]
	baseCur := budgetVectorCurrency(t, v[11])
	amt := func(n int64) money.Money { return money.New(n, baseCur) }

	f := kerneltest.New(t)
	setBaseCurrency(t, f, baseCur)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: baseCur, OwnerID: budgets.Shared, MonthlySavings: amt(acctSav)},
	)
	bs := []domain.Budget{
		{ID: "b1", Name: "b1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amt(b1)},
	}
	if b2 > 0 {
		bs = append(bs, domain.Budget{ID: "b2", Name: "b2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amt(b2)})
	}
	kerneltest.Seed(t, f, kernel.Budgets, bs...)
	savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"fixed","monthlyIncomeMinor":%d}`, inc))

	var view budgets.View
	switch wkind {
	case 0:
		view = budgets.View{From: date(time.March, 1), To: date(time.March, 7)}
	case 1:
		view = budgets.View{From: date(time.March, 29), To: date(time.April, 4)}
	case 2:
		view = budgets.View{From: date(time.March, 1), To: date(time.March, 31)}
	case 3:
		view = budgets.View{From: date(time.January, 1), To: date(time.March, 31)}
	case 4:
		view = budgets.View{From: date(time.January, 1), To: date(time.December, 31)}
	default:
		t.Fatalf("row %d: unknown wkind %d", row, wkind)
	}
	p := page(t, api, view)
	if p.Income.Amount != amt(wantInc) || p.Planned.Amount != amt(wantPlan) || p.Saved.Amount != amt(wantSav) {
		t.Fatalf("row %d (%s wk=%d): got inc=%v plan=%v sav=%v, want %v %v %v",
			row, baseCur, wkind, p.Income.Amount, p.Planned.Amount, p.Saved.Amount, amt(wantInc), amt(wantPlan), amt(wantSav))
	}
	if (p.Unassigned != nil) != wantHasU || (p.Unassigned != nil && *p.Unassigned != amt(wantU)) {
		t.Fatalf("row %d (%s wk=%d): Unassigned = %v, want has=%v val=%v", row, baseCur, wkind, p.Unassigned, wantHasU, amt(wantU))
	}
}
