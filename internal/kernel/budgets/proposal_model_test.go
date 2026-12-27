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

// TestBudgetsProposalMatchProvedModel compares budgets.API.Proposal (StartNow, StartSplit,
// Max ceiling, RestID, fixed/kept rows, missing rates, and deleted income categories) against
// formal/lean/CashFlux/BudgetsProposal.lean via formal/lean/vectors/budgets-proposal.tsv.
func TestBudgetsProposalMatchProvedModel(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(budgetsProposalVectors), "\n")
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

	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "c0", Name: "C0", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "carry-cat", Name: "Carry", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "jpy", Name: "Yen", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "JPY", OwnerID: budgets.Shared},
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, MonthlySavings: usd(acct)},
	)
	b0Cur := "USD"
	if b0Miss {
		b0Cur = "PLN"
	}
	bs := []domain.Budget{
		{ID: "b0", Name: "b0", CategoryID: "c0", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(b0Amt, b0Cur), LimitHistory: map[string]int64{"2026-02-01": 0, "2026-03-01": b0Amt}},
		{ID: "b1", Name: "b1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(b1Amt), LimitHistory: map[string]int64{"2026-02-01": 0, "2026-03-01": b1Amt}},
	}
	if b2Amt > 0 {
		bs = append(bs, domain.Budget{ID: "b2", Name: "b2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: usd(b2Amt), LimitHistory: map[string]int64{"2026-02-01": 0, "2026-03-01": b2Amt}})
	}
	var txns []domain.Transaction
	switch {
	case incGone:
		// All chosen income categories are deleted (Income=0), while pooled rollover provides inc.
		if inc > 0 {
			bs = append(bs, domain.Budget{
				ID: "carry-src", Name: "carry-src", CategoryID: "carry-cat", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
				Period: domain.PeriodMonthly, Limit: usd(1),
				LimitHistory: map[string]int64{"2026-02-01": inc, "2026-03-01": 0},
			})
		}
		savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"categories","budgetIncomeCategoryIDs":["deleted-cat"],"budgetIncomeAvgMonths":1,"budgetRolloverLeftover":%t}`, inc > 0))
	case incMiss:
		savePrefs(t, f, `{"budgetIncomeMode":"all","budgetIncomeAvgMonths":1}`)
		if inc > 0 {
			txns = append(txns, domain.Transaction{ID: "feb-inc", AccountID: "chk", CategoryID: "salary", Date: date(time.February, 5), Amount: usd(inc)})
		}
		txns = append(txns, domain.Transaction{ID: "feb-jpy", AccountID: "jpy", CategoryID: "salary", Date: date(time.February, 6), Amount: money.New(100, "JPY")})
	default:
		savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"fixed","monthlyIncomeMinor":%d}`, inc))
	}
	kerneltest.Seed(t, f, kernel.Budgets, bs...)
	if len(txns) > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, txns...)
	}

	ask := budgets.PlanAsk{Day: date(time.March, 1), Start: budgets.StartNow}
	if hasMax {
		ask.Max = ptr(usd(maxLim))
	}
	if b0Kept {
		ask.Kept = map[string]money.Money{"b0": money.New(b0Amt, b0Cur)}
	}
	if restB2 && b2Amt > 0 {
		ask.RestID = "b2"
	}

	got := propose(t, api, ask)
	if got.Fixed.Amount.Amount != wantFixed || got.Total.Amount.Amount != wantTotal || got.NoRoom != wantNoRoom {
		t.Fatalf("row %d: got fixed=%d total=%d noRoom=%v, want %d %d %v",
			row, got.Fixed.Amount.Amount, got.Total.Amount.Amount, got.NoRoom, wantFixed, wantTotal, wantNoRoom)
	}
	if (got.Unassigned != nil) != wantHasU || (got.Unassigned != nil && got.Unassigned.Amount != wantU) {
		t.Fatalf("row %d: Unassigned = %v, want has=%v val=%d", row, got.Unassigned, wantHasU, wantU)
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
		t.Fatalf("row %d: accounts(%d) + rows(%d) != total(%d)", row, got.Accounts.Amount.Amount, rowSum, got.Total.Amount.Amount)
	}
	if restB2 && b2Amt > 0 && (gotTakesRest != wantTakesRest || gotRestAmt != wantRestAmt) {
		t.Fatalf("row %d: b2 takesRest=%v amt=%d, want %v %d", row, gotTakesRest, gotRestAmt, wantTakesRest, wantRestAmt)
	}
}

func checkSplitVector(t *testing.T, row int, v []int64) {
	t.Helper()
	inc, acct, bN, bW, bS := v[1], v[2], v[3], v[4], v[5]
	wantN, wantW, wantS, wantTotal, wantU := v[6], v[7], v[8], v[9], v[10]

	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "needs", Name: "Needs", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed},
		domain.Category{ID: "wants", Name: "Wants", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
		domain.Category{ID: "saving", Name: "Saving", Kind: domain.KindExpense, CategoryClass: domain.ClassFlex},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared, MonthlySavings: usd(acct)},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "bn", Name: "bn", CategoryID: "needs", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(bN)},
		domain.Budget{ID: "bw", Name: "bw", CategoryID: "wants", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(bW)},
		domain.Budget{ID: "bs", Name: "bs", CategoryID: "saving", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: usd(bS)},
	)
	savePrefs(t, f, fmt.Sprintf(`{"budgetIncomeMode":"fixed","monthlyIncomeMinor":%d}`, inc))

	got := propose(t, api, budgets.PlanAsk{Day: date(time.March, 1), Start: budgets.StartSplit})
	byID := map[string]int64{}
	for _, r := range got.Rows {
		byID[r.ID] = r.Amount.Amount
	}
	if byID["bn"] != wantN || byID["bw"] != wantW || byID["bs"] != wantS {
		t.Fatalf("row %d: split rows = (%d, %d, %d), want (%d, %d, %d)",
			row, byID["bn"], byID["bw"], byID["bs"], wantN, wantW, wantS)
	}
	if got.Total.Amount.Amount != wantTotal || got.Unassigned == nil || got.Unassigned.Amount != wantU {
		t.Fatalf("row %d: total=%d unassigned=%v, want %d %d", row, got.Total.Amount.Amount, got.Unassigned, wantTotal, wantU)
	}
	if got.Accounts.Amount.Amount+byID["bn"]+byID["bw"]+byID["bs"] != got.Total.Amount.Amount {
		t.Fatalf("row %d: split parts do not add up to Total", row)
	}
}

// budgetsProposalVectors is a verbatim copy of formal/lean/vectors/budgets-proposal.tsv (137 rows).
const budgetsProposalVectors = `0	300000	0	0	5000	0	0	100000	0	0	50000	20000	0	5000	175000	0	0	0	1	125000
0	300000	0	0	5000	0	0	100000	0	0	50000	20000	1	5000	300000	0	1	145000	1	0
0	300000	0	0	5000	1	100000	40000	1	0	50000	20000	0	45000	100000	0	0	0	1	200000
0	300000	0	0	5000	1	40000	40000	1	0	50000	20000	0	45000	115000	1	0	0	1	185000
0	300000	0	0	5000	1	200000	100000	0	0	50000	20000	1	5000	200000	0	1	45000	1	100000
0	300000	0	0	5000	1	100000	100000	0	0	50000	20000	1	5000	100000	0	1	0	1	200000
0	300000	0	0	5000	0	0	400000	1	0	50000	20000	1	405000	455000	0	1	0	1	-155000
0	0	0	0	5000	0	0	100000	0	0	50000	20000	1	5000	175000	0	0	20000	0	0
0	50000	0	1	5000	0	0	10000	0	0	10000	10000	1	5000	35000	0	0	10000	0	0
0	300000	1	0	5000	0	0	100000	0	0	50000	20000	1	5000	175000	0	0	20000	0	0
0	300000	0	0	5000	0	0	100000	0	1	50000	20000	1	5000	75000	0	0	20000	0	0
0	100000	0	0	0	1	100000	50000	0	0	50000	0	0	0	100000	0	0	0	1	0
0	0	0	0	4	1	500	2919	1	0	103	102	1	2923	3128	1	0	102	0	0
0	37468	0	0	9203	1	500	6615	0	0	214	117	1	9203	16032	1	1	0	1	21436
0	2364	1	0	211	1	500	182	0	0	117	100	0	211	500	0	0	0	0	0
0	1145	0	1	0	0	0	243	1	0	114	242	0	243	599	0	0	0	0	0
0	14229	0	0	44	0	0	40719	0	0	13455	2574	0	44	56792	0	0	0	1	-42563
0	1025	0	0	1656	1	617	123	0	1	100	59226	1	1656	60982	1	0	59226	0	0
0	1003	0	0	3	0	0	102	0	0	101	9812	1	3	1003	0	1	797	1	0
0	1001	0	0	892	1	3949	127	1	0	102	101	0	1019	1222	0	0	0	1	-221
0	8373	0	1	4684	0	0	2096	0	0	111	110	1	4684	7001	0	0	110	0	0
0	25929	0	0	0	0	0	195	0	0	322	106	1	0	25929	0	1	25412	1	0
0	3117	0	0	452	1	128437	168	0	0	103	100	1	452	3117	0	1	2394	1	0
0	4198	0	0	1	1	502	14304	0	0	3423	734	1	1	502	0	1	0	1	3696
0	1042	0	0	9	1	32730	48588	0	0	21323	203	0	9	32730	0	0	0	1	-31688
0	2888	0	0	1	0	0	130	0	0	106	101	0	1	338	0	0	0	1	2550
0	1001	0	0	109	0	0	16464	0	0	21967	334	0	109	38874	0	0	0	1	-37873
0	10192	0	0	103	0	0	106	0	0	106	14921	0	103	15236	0	0	0	1	-5044
0	1000	0	1	2374	0	0	809	0	0	168	103	0	2374	3454	0	0	0	0	0
0	1043	0	0	2	0	0	51533	0	0	24268	587	0	2	76390	0	0	0	1	-75347
0	1000	0	0	1103	1	576	59954	0	1	16305	305	1	1103	17713	1	0	305	0	0
0	2104	1	0	2511	0	0	4018	1	0	177	112	1	6529	6818	0	0	112	0	0
0	20560	0	0	487	0	0	102	0	1	3401	712	1	487	4600	0	0	712	0	0
0	1004	0	0	3251	1	5284	663	1	0	1046	101	1	3914	4960	0	1	0	1	-3956
0	0	0	0	2704	0	0	115	0	0	100	60273	1	2704	63192	0	0	60273	0	0
0	1777	0	0	8	0	0	3691	0	0	106	105	0	8	3910	0	0	0	1	-2133
0	7161	0	0	0	0	0	883	1	0	2290	1650	0	883	4823	0	0	0	1	2338
0	1177	0	0	48	1	3617	1044	1	0	115	114	0	1092	1321	0	0	0	1	-144
0	1275	0	0	9875	0	0	118	0	0	101	75636	1	9875	10094	0	1	0	1	-8819
0	1039	0	0	6	0	0	105	1	0	100	30983	0	111	31194	0	0	0	1	-30155
0	1198	0	0	6	1	29750	101	0	0	83880	3367	0	6	29750	0	0	0	1	-28552
0	6909	0	0	3221	1	304261	632	0	0	103	102	1	3221	6909	0	1	2953	1	0
0	1028	0	0	4092	1	2028	159	0	0	100	53469	1	4092	4351	1	1	0	1	-3323
0	2790	1	0	125	0	0	352	0	0	159	100	0	125	736	0	0	0	0	0
0	0	0	0	5707	1	118332	1070	0	0	174	173	1	5707	7124	0	0	173	0	0
0	163389	0	0	20	1	581	100	0	0	15158	20662	1	20	581	0	1	0	1	162808
0	1816	0	0	175	1	500	146	1	0	113	101	0	321	500	0	0	0	1	1316
0	1000	0	0	2	1	658	5253	1	0	516	131	1	5255	5771	1	1	0	1	-4771
0	0	0	0	1	1	22550	521	0	0	104	103	1	1	729	0	0	103	0	0
0	1036	1	0	0	1	73491	262	1	0	133	132	1	262	527	0	0	132	0	0
0	1850	0	0	209	1	114881	180	0	0	103	100	0	209	592	0	0	0	1	1258
0	32592	0	0	232	0	0	203	1	0	138	100	1	435	32592	0	1	32019	1	0
0	1280	0	0	24	0	0	107	0	0	100	8057	1	24	1280	0	1	1049	1	0
0	127837	0	0	1	0	0	152	0	0	103	102	0	1	358	0	0	0	1	127479
0	1325	1	0	1	1	150197	104	0	0	103	45990	1	1	46198	0	0	45990	0	0
0	1003	0	0	227	1	6867	198	1	0	581	196	0	425	1202	0	0	0	1	-199
0	1039	0	0	15014	0	0	4233	0	0	1544	136	1	15014	20791	0	1	0	1	-19752
0	2407	0	0	766	0	0	225	0	0	128	23519	1	766	2407	0	1	1288	1	0
0	0	0	0	1839	1	7967	146	0	0	113	104	0	1839	2202	0	0	0	0	0
0	5072	0	0	359	0	0	330	0	0	105	100	1	359	5072	0	1	4278	1	0
0	0	0	0	1	1	7558	376	0	0	119	118	0	1	614	0	0	0	0	0
0	97435	0	0	562	1	547	9237	0	0	2453	148	0	562	12400	1	0	0	1	85035
0	1020	1	0	243	1	2276	100	0	0	100	469	0	243	912	0	0	0	0	0
0	1000	0	0	136	1	633	108	1	0	107	102	0	244	453	0	0	0	1	547
0	2897	0	0	7400	0	0	139	1	0	106	32201	1	7539	7645	0	1	0	1	-4748
0	1071	0	0	0	0	0	123049	0	0	30248	424	1	0	153297	0	1	0	1	-152226
0	1007	0	0	54	0	0	46873	0	0	19608	535	0	54	67070	0	0	0	1	-66063
0	7172	0	0	1435	1	378252	895	0	0	110	101	0	1435	2541	0	0	0	1	4631
0	0	0	1	3	0	0	91206	1	0	31174	3909	0	91209	126292	0	0	0	0	0
0	1014	0	0	5	0	0	272	0	0	103	100	0	5	480	0	0	0	1	534
0	246211	0	0	27	1	587	190	1	0	125	100	0	217	442	0	0	0	1	245769
0	1004	0	0	51	1	804	103	1	0	27286	8213	0	154	804	0	0	0	1	200
0	1000	0	0	7179	1	1019	494	0	0	365	108	0	7179	8146	1	0	0	1	-7146
0	15236	1	0	27	1	500	25342	0	0	126	253	1	27	753	0	0	253	0	0
0	1007	0	0	262	1	758	105	0	0	48232	4583	0	262	758	0	0	0	1	249
0	1166	0	0	37	0	0	1800	0	0	103	102	1	37	1940	0	1	0	1	-774
0	0	0	0	0	1	6163	13830	1	0	2949	132	0	13830	16911	1	0	0	0	0
0	1005	0	0	5	1	7029	360	1	0	231	102	0	365	698	0	0	0	1	307
0	74884	0	0	539	0	0	254	0	0	126	101	0	539	1020	0	0	0	1	73864
0	1260	0	0	3	1	7796	3174	1	0	102	101	1	3177	3279	0	1	0	1	-2019
0	1047	0	0	302	1	2335	146	1	0	100	94736	1	448	1047	0	1	499	1	0
0	1000	0	0	3229	1	1166	640	0	0	1024	127	0	3229	5020	1	0	0	1	-4020
0	1320	0	0	63	0	0	162	0	0	101	100	0	63	426	0	0	0	1	894
0	1000	0	0	0	0	0	102	0	0	79621	19589	0	0	99312	0	0	0	1	-98312
0	62556	0	0	1523	1	515	100	0	0	4437	1748	1	1523	6060	1	1	0	1	56496
0	1026	0	1	217	1	48330	6844	1	0	2108	443	1	7061	9612	0	0	443	0	0
0	1022	1	0	85	0	0	1848	1	0	183	310	1	1933	2426	0	0	310	0	0
0	39041	0	0	24	0	0	123	1	0	123	125690	1	147	39041	0	1	38771	1	0
0	1116	1	0	19	0	0	100	0	0	50390	597	0	19	51106	0	0	0	0	0
0	1621	0	0	4	1	501	208	0	0	143	100	1	4	501	0	1	146	1	1120
0	0	0	0	11905	0	0	100	0	0	227	100	1	11905	12332	0	0	100	0	0
0	1001	0	0	7	1	1191	154	0	0	153	104	0	7	418	0	0	0	1	583
1	300000	5000	100000	50000	20000	150000	90000	55000	300000	0
1	100000	0	30000	20000	10000	50000	30000	20000	100000	0
1	100000	30000	10000	10000	10000	50000	30000	0	110000	-10000
1	100001	0	100	100	100	50001	30000	20000	100001	0
1	99999	1000	1000	1000	1000	49999	30000	19000	99999	0
1	234395	2	277	148	26132	117198	70318	46877	234395	0
1	1029	4	100	103	126	514	309	202	1029	0
1	1018	19857	25460	100	107	509	305	0	20671	-19653
1	11345	15848	5067	102	106	5673	3403	0	24924	-13579
1	120592	167	102	105	392	60296	36178	23951	120592	0
1	1007	7686	102	105	104	504	302	0	8492	-7485
1	1305	0	147	530	1937	653	391	261	1305	0
1	5635	922	3453	21244	101	2818	1690	205	5635	0
1	1061	61	288	3231	4638	531	318	151	1061	0
1	1009	6281	3692	25579	100	504	303	0	7088	-6079
1	29114	0	309	3764	100	14557	8734	5823	29114	0
1	1030	2	25089	100	111	515	309	204	1030	0
1	1000	1672	107	2538	8041	500	300	0	2472	-1472
1	1000	39	138	265	4745	500	300	161	1000	0
1	1044	11	782	12429	100	522	313	198	1044	0
1	2689	0	107	122	1273	1344	807	538	2689	0
1	20421	28	30527	100	109	10211	6126	4056	20421	0
1	6415	678	137	520	2951	3208	1924	605	6415	0
1	1048	7	114	146	529	524	314	203	1048	0
1	1013	12	101	102	142	506	304	191	1013	0
1	130614	4045	113	304	175	65307	39184	22078	130614	0
1	1000	265	100	107	234	500	300	0	1065	-65
1	8700	3	118	3829	29813	4350	2610	1737	8700	0
1	1000	3	54818	101	112	500	300	197	1000	0
1	51097	2352	28436	101	106	25549	15329	7867	51097	0
1	4349	20	119	3575	25462	2174	1305	850	4349	0
1	8755	970	101	108	171	4378	2626	781	8755	0
1	163676	0	103	150	213	81838	49103	32735	163676	0
1	1025	14872	4092	9595	100	513	307	0	15692	-14667
1	1973	4	101	102	109	986	592	391	1973	0
1	5873	2184	15979	100	106	2936	1762	0	6882	-1009
1	1176	7	1042	8593	100	588	353	228	1176	0
1	1011	0	101	124	315	506	303	202	1011	0
1	1004	115	103	102	341	502	301	86	1004	0
1	1066	194	20901	100	115	533	320	19	1066	0
1	1085	3028	439	50999	100	543	325	0	3896	-2811
1	3441	3848	1259	100	106	1721	1032	0	6601	-3160
1	80376	15	115	242	1137	40188	24113	16060	80376	0
1	81171	0	1165	31245	100	40586	24351	16234	81171	0
1	4721	0	100	106	105	2361	1416	944	4721	0`
