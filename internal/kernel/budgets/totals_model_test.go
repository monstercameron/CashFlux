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
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestBudgetsTotalsMatchProvedModel compares budgets.API.Page (unassigned, Planned,
// Saved, CarriedIn, Income, and sub-month / whole-month window scaling) against the
// Lean model in formal/lean/CashFlux/BudgetsTotals.lean via budgets-totals.tsv.
func TestBudgetsTotalsMatchProvedModel(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(budgetsTotalsVectors), "\n")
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

	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
		domain.Category{ID: "carry-cat", Name: "CarryCat", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "jpy", Name: "Yen", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "JPY", OwnerID: budgets.Shared},
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, MonthlySavings: usd(acctSav)},
	)
	makeBudget := func(id, cat string, lim int64, isSav, isTrk, isMiss bool) domain.Budget {
		cur := "USD"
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
			Period: domain.PeriodMonthly, Limit: usd(1),
			LimitHistory: map[string]int64{"2026-02-01": car, "2026-03-01": 0},
		})
		if carMiss {
			txns = append(txns, domain.Transaction{
				ID: "feb-jpy", AccountID: "jpy", CategoryID: "carry-cat",
				Date: date(time.February, 10), Amount: money.New(-500, "JPY"),
			})
		}
	}
	kerneltest.Seed(t, f, kernel.Budgets, bs...)

	switch {
	case gone:
		savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"categories","budgetIncomeCategoryIDs":["salary","deleted-cat"],"budgetIncomeAvgMonths":1,"budgetRolloverLeftover":%t}`, pooled))
		if inc > 0 {
			txns = append(txns, domain.Transaction{ID: "feb-inc", AccountID: "chk", CategoryID: "salary", Date: date(time.February, 5), Amount: usd(inc)})
		}
		if incMiss {
			txns = append(txns, domain.Transaction{ID: "feb-inc-jpy", AccountID: "jpy", CategoryID: "salary", Date: date(time.February, 6), Amount: money.New(100, "JPY")})
		}
	case incMiss:
		savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"all","budgetIncomeAvgMonths":1,"budgetRolloverLeftover":%t}`, pooled))
		if inc > 0 {
			txns = append(txns, domain.Transaction{ID: "feb-inc", AccountID: "chk", CategoryID: "salary", Date: date(time.February, 5), Amount: usd(inc)})
		}
		txns = append(txns, domain.Transaction{ID: "feb-inc-jpy", AccountID: "jpy", CategoryID: "salary", Date: date(time.February, 6), Amount: money.New(100, "JPY")})
	default:
		savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"fixed","monthlyIncomeMinor":%d,"budgetRolloverLeftover":%t}`, inc, pooled))
	}
	if len(txns) > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, txns...)
	}

	p := page(t, api, monthView(time.March, ""))
	if p.Planned.Amount.Amount != wantPlan || (!p.Planned.Complete()) != wantPlanMiss {
		t.Fatalf("row %d: Planned = %+v, want amount=%d miss=%v", row, p.Planned, wantPlan, wantPlanMiss)
	}
	if p.Saved.Amount.Amount != wantSav || (!p.Saved.Complete()) != wantSavMiss {
		t.Fatalf("row %d: Saved = %+v, want amount=%d miss=%v", row, p.Saved, wantSav, wantSavMiss)
	}
	if (!p.CarriedIn.Complete()) != carMiss {
		t.Fatalf("row %d: CarriedIn = %+v, want miss=%v", row, p.CarriedIn, carMiss)
	}
	if !carMiss && p.CarriedIn.Amount.Amount != car {
		t.Fatalf("row %d: CarriedIn = %+v, want amount=%d", row, p.CarriedIn, car)
	}
	if (p.Unassigned != nil) != wantHasU {
		t.Fatalf("row %d: Unassigned = %v, want has=%v (val=%d) [inc=%+v car=%+v plan=%+v sav=%+v gone=%v]",
			row, p.Unassigned, wantHasU, wantU, p.Income, p.CarriedIn, p.Planned, p.Saved, p.IncomeCategoriesGone)
	}
	if p.Unassigned != nil {
		if p.Unassigned.Amount != wantU {
			t.Fatalf("row %d: Unassigned = %d, want %d", row, p.Unassigned.Amount, wantU)
		}
		if p.Income.Amount.Amount+p.CarriedIn.Amount.Amount != p.Planned.Amount.Amount+p.Saved.Amount.Amount+p.Unassigned.Amount {
			t.Fatalf("row %d: conservation broken", row)
		}
	}
}

func checkScalingTotalsVector(t *testing.T, row int, v []int64) {
	t.Helper()
	wkind, inc, b1, b2, acctSav := v[1], v[2], v[3], v[4], v[5]
	wantInc, wantPlan, wantSav, wantHasU, wantU := v[6], v[7], v[8], v[9] == 1, v[10]

	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, MonthlySavings: usd(acctSav)},
	)
	bs := []domain.Budget{
		{ID: "b1", Name: "b1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(b1)},
	}
	if b2 > 0 {
		bs = append(bs, domain.Budget{ID: "b2", Name: "b2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(b2)})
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
	if p.Income.Amount.Amount != wantInc || p.Planned.Amount.Amount != wantPlan || p.Saved.Amount.Amount != wantSav {
		t.Fatalf("row %d (wk=%d): got inc=%d plan=%d sav=%d, want %d %d %d",
			row, wkind, p.Income.Amount.Amount, p.Planned.Amount.Amount, p.Saved.Amount.Amount, wantInc, wantPlan, wantSav)
	}
	if (p.Unassigned != nil) != wantHasU || (p.Unassigned != nil && p.Unassigned.Amount != wantU) {
		t.Fatalf("row %d (wk=%d): Unassigned = %v, want has=%v val=%d", row, wkind, p.Unassigned, wantHasU, wantU)
	}
}

// budgetsTotalsVectors is a verbatim copy of formal/lean/vectors/budgets-totals.tsv (204 rows).
const budgetsTotalsVectors = `0	100000	0	0	0	0	60000	0	0	0	40000	1	0	0	0	60000	0	40000	0	1	0
0	100000	0	0	5000	0	60000	0	0	0	20000	1	0	0	15000	60000	0	35000	0	1	10000
0	100000	0	0	0	0	80000	0	0	0	30000	1	0	0	10000	80000	0	40000	0	1	-20000
0	0	0	0	0	0	50000	0	0	0	0	1	0	0	0	50000	0	0	0	0	0
0	0	0	1	25000	0	10000	0	0	0	0	1	0	0	0	10000	0	0	0	0	0
0	80000	0	1	0	0	50000	0	0	0	10000	1	0	0	0	50000	0	10000	0	1	20000
0	100000	1	0	0	0	50000	0	0	0	10000	1	0	0	0	50000	0	10000	0	0	0
0	100000	0	0	0	1	50000	0	0	0	10000	1	0	0	0	50000	0	10000	0	0	0
0	100000	0	0	0	0	50000	0	0	1	10000	1	0	0	0	0	1	10000	0	0	0
0	100000	0	0	0	0	50000	0	0	0	10000	1	0	1	0	50000	0	0	1	0	0
0	100000	0	0	0	0	50000	0	1	0	30000	1	1	0	20000	0	0	20000	0	1	80000
0	0	0	0	30000	0	20000	0	0	0	10000	1	0	0	0	20000	0	10000	0	1	0
0	1747	0	0	0	1	2	0	0	0	13	1	0	0	108	2	0	121	0	0	0
0	1957	0	0	0	0	1	1	0	0	16	1	0	0	7486	0	0	7503	0	1	-5546
0	0	0	0	0	0	378	0	0	0	9	1	0	0	0	378	0	9	0	0	0
0	277	0	0	0	0	40880	0	0	0	1	1	0	0	174	40880	0	175	0	1	-40778
0	128	0	0	0	0	283	1	0	1	26	1	0	0	24	0	0	50	1	0	0
0	14912	0	0	0	0	91355	1	0	0	602	1	0	0	4056	0	0	96013	0	1	-81101
0	46993	0	0	0	0	4	0	1	0	30635	1	1	0	2	0	0	2	0	1	46991
0	141	0	0	0	0	15016	0	0	0	53287	0	0	0	1445	68303	0	1445	0	1	-69607
0	113	0	0	0	0	268	0	0	0	12939	1	0	0	0	268	0	12939	0	1	-13094
0	153	0	0	0	0	27445	0	0	0	180	0	0	0	1586	27625	0	1586	0	1	-29058
0	101	0	0	0	0	61	0	0	0	1	1	1	0	10	61	0	10	0	1	30
0	598	0	0	1	0	11505	0	0	0	112	1	0	0	2030	11505	0	2142	0	1	-13048
0	0	0	0	901	0	5	1	0	0	69252	0	0	1	1027	0	1	1032	0	0	0
0	0	0	0	1	1	2	0	0	0	206913	0	0	0	1471	206915	0	1471	0	0	0
0	1652	0	0	912	0	76048	0	0	0	1679	1	0	0	1	76048	0	1680	0	1	-75164
0	36484	0	0	0	0	243999	0	0	0	1694	1	0	0	28	243999	0	1722	0	1	-209237
0	4719	0	0	395	1	40203	1	0	0	650	1	0	0	0	0	0	40853	0	0	0
0	19866	0	0	0	0	1	1	0	0	3509	1	1	0	819	0	0	820	0	1	19046
0	100	0	0	0	0	73	0	0	0	456	1	1	1	37702	73	0	37702	1	0	0
0	0	0	1	0	0	262	0	0	0	5	1	0	0	19972	262	0	19977	0	0	0
0	440005	0	0	0	0	16	0	0	0	30432	1	0	0	0	16	0	30432	0	1	409557
0	234	0	0	0	0	7045	0	0	0	4	1	0	0	3	7045	0	7	0	1	-6818
0	57649	0	0	0	0	134092	1	0	0	331	1	0	0	1738	0	0	136161	0	1	-78512
0	71968	1	0	0	0	59	0	1	1	314	1	0	0	28344	0	1	28658	0	0	0
0	1007	0	0	0	0	23179	0	0	0	10	1	0	0	1416	23179	0	1426	0	1	-23598
0	100	0	0	0	0	36	0	0	0	355	1	0	0	7905	36	0	8260	0	1	-8196
0	291	1	0	0	0	446	0	0	0	5	0	0	0	1	451	0	1	0	0	0
0	117	0	0	17	0	7569	0	0	0	258832	1	0	0	142	7569	0	258974	0	1	-266409
0	113	0	0	1997	0	333	0	0	0	4812	1	0	0	34890	333	0	39702	0	1	-37925
0	121130	0	0	0	0	6	0	0	0	325	1	0	0	1	6	0	326	0	1	120798
0	2022	0	0	0	0	6786	0	1	0	1	0	0	0	31	1	0	31	0	1	1990
0	100	0	0	0	0	28	1	0	0	116123	1	0	0	23321	0	0	139472	0	1	-139372
0	0	0	0	11	0	3	0	0	0	10	0	0	0	169	13	0	169	0	1	-171
0	41540	0	1	0	0	31	0	0	0	94	1	0	0	6108	31	0	6202	0	1	35307
0	100	0	0	0	0	12	1	1	0	28219	0	0	0	0	28219	0	0	0	1	-28119
0	117	1	1	14000	0	48	0	0	0	7	1	0	0	45	48	0	52	0	0	0
0	335	1	0	10	1	1002	0	0	0	1	1	0	0	3	1002	0	4	0	0	0
0	22920	0	0	0	0	3	0	0	0	35	0	0	0	12065	38	0	12065	0	1	10817
0	57013	0	0	0	0	2	0	0	0	7887	1	0	1	1102	2	0	1102	1	0	0
0	102	0	1	0	0	994	0	0	0	1	0	0	0	4831	995	0	4831	0	1	-5724
0	114	0	0	0	0	1677	1	0	0	12	1	1	0	29066	0	0	30743	0	1	-30629
0	15148	0	0	71	0	7	0	1	0	70	0	1	0	197	0	0	197	0	1	15022
0	115400	0	0	0	0	3	0	0	0	226	1	0	0	0	3	0	226	0	1	115171
0	1001	0	0	0	0	29317	1	0	0	4	0	0	0	1410	4	0	30727	0	1	-29730
0	101	0	0	0	0	24	1	1	0	107992	0	0	0	15190	107992	0	15190	0	1	-123081
0	253603	0	0	0	0	62	1	0	0	106173	0	0	0	59	106173	0	121	0	1	147309
0	1468	0	0	6872	0	2	0	0	0	7	1	0	0	6997	2	0	7004	0	1	1334
0	65041	0	0	0	0	13	0	0	0	114220	1	0	0	938	13	0	115158	0	1	-50130
0	94389	0	0	0	0	16	1	0	0	1	0	0	0	1613	1	0	1629	0	1	92759
0	161	0	1	28	0	5436	1	0	0	60	0	1	0	58	0	0	5494	0	1	-5305
0	100	0	0	595	0	979	0	0	0	2	1	0	0	5840	979	0	5842	0	1	-6126
0	3475	0	0	0	0	1	0	1	0	13	1	0	0	4907	0	0	4920	0	1	-1445
0	100	0	0	15415	0	440	0	0	0	1847	1	0	0	1	440	0	1848	0	1	13227
0	122	0	0	0	0	950	0	0	1	18741	1	0	0	51	0	1	18792	0	0	0
0	101	0	0	0	0	184	0	0	0	312	1	0	0	2	184	0	314	0	1	-397
0	0	1	0	0	0	1052	1	0	0	4	1	0	0	26	0	0	1082	0	0	0
0	36728	0	0	3	0	20	0	1	0	1	1	0	0	273	0	0	274	0	1	36457
0	0	0	0	30	0	30	0	0	0	350	0	0	0	12	380	0	12	0	1	-362
0	113	0	0	0	0	12	0	0	1	67499	1	0	0	1321	0	1	68820	0	0	0
0	113	0	0	844	0	204	0	0	0	11	1	0	0	74	204	0	85	0	1	668
0	141	0	0	40	1	808	0	0	0	7	1	0	0	5	808	0	12	0	0	0
0	0	0	0	0	0	42	0	0	0	10	1	0	0	0	42	0	10	0	0	0
0	61687	0	0	0	0	2	0	0	0	45329	1	0	0	15	2	0	45344	0	1	16341
0	100	0	0	0	0	17	0	0	0	161105	1	0	0	15	17	0	161120	0	1	-161037
0	349	0	0	0	0	8184	1	0	0	243064	1	1	0	118	0	0	8302	0	1	-7953
0	178	0	0	0	0	5710	0	0	0	13	1	0	0	331	5710	0	344	0	1	-5876
0	243	0	0	0	0	654	1	0	0	13	0	0	0	3467	13	0	4121	0	1	-3891
0	0	1	0	28288	0	1024	1	0	0	39295	1	1	0	1	0	0	1025	0	0	0
0	12590	0	0	1	0	9	1	0	0	127304	1	0	0	71	0	0	127384	0	1	-114793
0	54433	0	0	12	0	28	1	0	1	103611	0	0	0	57	103611	0	57	1	0	0
0	105	1	0	28292	0	1028	0	0	0	4	0	1	0	2	1028	0	2	0	0	0
0	2768	0	0	11	0	1	0	0	0	10	1	0	0	105	1	0	115	0	1	2663
0	156547	0	0	0	0	30	0	0	0	413	1	0	0	0	30	0	413	0	1	156104
0	100	0	0	0	0	2	0	0	0	28329	1	0	0	1063	2	0	29392	0	1	-29294
0	126	0	0	1433	0	793	1	0	0	152	1	0	0	0	0	0	945	0	1	614
0	101	1	0	0	0	104	0	0	0	1	1	0	0	5	104	0	6	0	0	0
0	3104	0	0	0	0	18107	0	0	0	59	0	1	0	185	18107	0	185	0	1	-15188
0	111	0	1	0	0	1419	0	0	0	10	1	0	0	136	1419	0	146	0	1	-1454
0	107157	0	0	944	0	8	1	0	0	25263	1	1	0	1	0	0	9	0	1	108092
0	111	0	0	3338	0	650	0	0	0	9	1	1	0	8	650	0	8	0	1	2791
0	138	0	0	0	1	2469	1	0	0	1	0	0	0	1186	1	0	3655	0	0	0
0	120	0	0	3987	0	54547	1	0	0	1	0	0	1	16	0	1	54563	0	0	0
0	210	0	0	0	0	15853	1	0	0	217964	1	1	0	234	0	0	16087	0	1	-15877
0	522	0	0	0	0	126118	0	0	0	549	0	0	0	3	126667	0	3	0	1	-126148
0	101	1	0	31	0	287	0	0	1	2	0	0	0	1564	2	1	1564	0	0	0
0	0	0	0	1590	0	54	0	0	0	233782	1	0	0	1716	54	0	235498	0	1	-233962
0	105	0	0	0	1	4	0	0	0	47284	0	0	0	1586	47288	0	1586	0	0	0
0	0	0	1	0	0	206	0	0	0	1	1	0	0	75	206	0	76	0	0	0
0	100	0	0	0	0	1	0	0	0	28972	1	0	0	1706	1	0	30678	0	1	-30579
0	526	0	0	0	0	169	0	0	0	8	1	0	0	2	169	0	10	0	1	347
0	0	0	0	10	0	298	1	0	0	9	1	0	0	3	0	0	310	0	1	-300
0	701	0	0	0	0	36184	0	0	0	727	1	0	0	14421	36184	0	15148	0	1	-50631
0	176504	0	0	0	0	19	1	0	1	402	0	0	0	0	402	0	0	1	0	0
0	113604	0	0	1	0	1	0	0	0	7134	0	0	0	4444	7135	0	4444	0	1	102026
0	11159	0	0	0	0	2	1	0	0	27569	1	0	0	47	0	0	27618	0	1	-16459
0	316	0	1	10327	0	48599	0	0	0	854	1	0	0	0	48599	0	854	0	1	-38810
0	0	0	0	5	0	86	0	0	0	1749	0	0	0	3	1835	0	3	0	1	-1833
0	1009	0	0	0	1	1676	0	0	0	11	1	0	0	0	1676	0	11	0	0	0
0	101	0	0	112	0	3824	0	0	0	5231	0	0	0	109	9055	0	109	0	1	-8951
0	0	1	0	1	1	15	0	0	0	50335	1	1	0	29	15	0	29	0	0	0
1	0	100000	50000	0	50000	22581	11290	11290	1	1
1	0	200000	100000	0	100000	45161	22581	22581	1	-1
1	0	100000	30000	70000	0	22581	22580	0	1	1
1	1	100000	50000	0	50000	23010	11506	11506	1	-2
1	2	100000	50000	0	50000	100000	50000	50000	1	0
1	3	100000	50000	0	50000	300000	150000	150000	1	0
1	4	100000	50000	0	50000	1200000	600000	600000	1	0
1	2	100000	33333	33334	33333	100000	66667	33333	1	0
1	3	100000	33333	33334	33333	300000	200001	99999	1	0
1	4	100000	33333	33334	33333	1200000	800004	399996	1	0
1	0	100000	33333	33334	33333	22581	15054	7527	1	0
1	1	100000	33333	33334	33333	23010	15341	7670	1	-1
1	2	5886	129	256	3	5886	385	3	1	5498
1	2	419	206	205	8	419	411	8	1	0
1	1	2287	412	1820	55	526	514	12	1	0
1	1	107	493	108	3	24	138	0	1	-114
1	4	120	122	121	0	1440	2916	0	1	-1476
1	4	203	102	101	0	2436	2436	0	1	0
1	4	112971	14542	3661	40	1355652	218436	480	1	1136736
1	1	20648	4138	1450	69	4751	1285	16	1	3450
1	3	23612	20833	1760	1019	70836	67779	3057	1	0
1	0	7425	100	6081	1244	1677	1396	281	1	0
1	4	108	303	102	1	1296	4860	12	1	-3576
1	3	11508	3190	501	0	34524	11073	0	1	23451
1	0	83334	1288	6792	163	18817	1825	37	1	16955
1	0	4323	3310	621	392	976	887	89	1	0
1	4	432	115	114	33741	5184	2748	404892	1	-402456
1	1	178	100	103	9166	41	47	2109	1	-2115
1	0	115	100	32773	288	26	7423	65	1	-7462
1	3	100	215	100	0	300	945	0	1	-645
1	3	243	142	101	0	729	729	0	1	0
1	2	402	264	135	3	402	399	3	1	0
1	0	140585	100	31275	3910	31745	7085	883	1	23777
1	1	125	127	100	53210	29	52	12244	1	-12267
1	3	2806	2612	179	15	8418	8373	45	1	0
1	2	6814	4311	1622	881	6814	5933	881	1	0
1	3	63389	100	61711	1578	190167	185433	4734	1	0
1	1	100	5548	11052	71	23	3821	16	1	-3814
1	0	101	1626	473	116	23	474	26	1	-477
1	2	22532	100	8514	13918	22532	8614	13918	1	0
1	2	258	100	107	1	258	207	1	1	50
1	0	80961	100	54113	26748	18282	12242	6040	1	0
1	4	26864	115	114	1	322368	2748	12	1	319608
1	1	112	7986	13489	2508	26	4942	577	1	-5493
1	2	108	100	116638	1209	108	116738	1209	1	-117839
1	1	101	163	100	58493	23	61	13460	1	-13498
1	0	177	100	40626	13261	40	9197	2994	1	-12151
1	1	3909	7879	198	2	899	1858	0	1	-959
1	1	20655	12338	1457	6860	4753	3174	1579	1	0
1	4	2408	117	100	2191	28896	2604	26292	1	0
1	3	4084	103	100	3881	12252	609	11643	1	0
1	0	205	103	102	0	46	46	0	1	0
1	3	5424	4050	1361	13	16272	16233	39	1	0
1	4	52202	47771	4122	309	626424	622716	3708	1	0
1	1	369	185	184	0	85	86	0	1	-1
1	4	6326	4148	1459	719	75912	67284	8628	1	0
1	4	16338	1876	211	14	196056	25044	168	1	170844
1	3	8471	153	280	52	25413	1299	156	1	23958
1	3	11663	8999	2214	450	34989	33639	1350	1	0
1	3	146	148	107	3	438	765	9	1	-336
1	1	11067	10827	202	38	2547	2539	9	1	-1
1	2	1909	1268	627	14	1909	1895	14	1	0
1	3	287	140	140	7	861	840	21	1	0
1	2	399	298	101	0	399	399	0	1	0
1	4	105	3467	779	38	1260	50952	456	1	-50148
1	3	108	110	102	20361	324	636	61083	1	-61395
1	3	36784	23773	12892	119	110352	109995	357	1	0
1	2	24634	107	21850	2677	24634	21957	2677	1	0
1	0	100	100	41128	1475	23	9310	333	1	-9620
1	0	410	269	141	0	93	93	0	1	0
1	1	305	205	100	0	71	70	0	1	1
1	3	31559	101	4169	1380	94677	12810	4140	1	77727
1	0	16117	120	119	18	3639	54	4	1	3581
1	4	440	277	148	15	5280	5100	180	1	0
1	2	65229	592	207	106	65229	799	106	1	64324
1	0	4680	2650	2009	21	1057	1052	5	1	0
1	4	138	100	9611	2726	1656	116532	32712	1	-147588
1	0	242	136	103	3	55	54	1	1	0
1	2	3095	922	281	4	3095	1203	4	1	1888
1	0	1198	1073	113	12	271	268	3	1	0
1	4	100	2489	7992	84	1200	125772	1008	1	-125580
1	3	100	100	6315	3526	300	19245	10578	1	-29523
1	4	157	287	102	0	1884	4668	0	1	-2784
1	2	15254	101	100	15053	15254	201	15053	1	0
1	2	2833	10900	275	46	2833	11175	46	1	-8388
1	1	114	132	103	0	26	55	0	1	-29
1	2	101	100	9875	2990	101	9975	2990	1	-12864
1	4	14325	114	102	14109	171900	2592	169308	1	0
1	2	877	112	111	9610	877	223	9610	1	-8956
1	3	210	100	1235	6639	630	4005	19917	1	-23292
1	3	343	236	107	0	1029	1029	0	1	0
1	3	514	388	131	7	1542	1557	21	1	-36`
