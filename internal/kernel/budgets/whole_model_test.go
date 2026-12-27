// SPDX-License-Identifier: MIT

package budgets

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestBudgetsWholeMatchProvedModel compares whole.go's guidance, runsOutAfter, and
// multi-period wholeLimit arithmetic against formal/lean/CashFlux/BudgetsWhole.lean
// via formal/lean/vectors/budgets-whole.tsv.
func TestBudgetsWholeMatchProvedModel(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(budgetsWholeVectors), "\n")
	if len(lines) < 170 {
		t.Fatalf("budgets-whole.tsv has only %d lines, want >= 170", len(lines))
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
			checkWholeGuidanceAndRunsOutVector(t, idx+1, v)
		case 1:
			checkWholeLimitPeriodsVector(t, idx+1, v)
		default:
			t.Fatalf("line %d: unknown kind %d", idx+1, v[0])
		}
	}
}

func checkWholeGuidanceAndRunsOutVector(t *testing.T, row int, v []int64) {
	t.Helper()
	lim, sp, bLate, b1, b2, bSmooth, pbt, proj := v[1], v[2], v[3], v[4], v[5], v[6], v[7], v[8]
	daysLeft := int(v[9])
	wantLeft, wantBills, wantFree, wantPerDay := v[10], v[11], v[12], v[13]
	wantEndsWith, wantLasts, wantHasRO, wantRO := v[14], v[15] == 1, v[16] == 1, int(v[17])

	limitM := money.New(lim, "USD")
	spentM := money.New(sp, "USD")
	leftM, err := limitM.Sub(spentM)
	if err != nil {
		t.Fatalf("row %d: left: %v", row, err)
	}
	if leftM.Amount != wantLeft {
		t.Fatalf("row %d: Left = %d, want %d", row, leftM.Amount, wantLeft)
	}
	billsM := money.New(bLate+b1+b2+bSmooth, "USD")
	if billsM.Amount != wantBills {
		t.Fatalf("row %d: Bills = %d, want %d", row, billsM.Amount, wantBills)
	}
	pbtM := money.New(pbt, "USD")
	projM := money.New(proj, "USD")

	endsWith, free, lasts, err := wholeEndsAndFree(limitM, leftM, billsM, pbtM, projM)
	if err != nil {
		t.Fatalf("row %d: wholeEndsAndFree: %v", row, err)
	}
	perDay := wholePerDay(free, daysLeft)
	if endsWith.Amount != wantEndsWith || free.Amount != wantFree || lasts != wantLasts || perDay.Amount != wantPerDay {
		t.Fatalf("row %d: got ends=%d free=%d lasts=%v perDay=%d, want %d %d %v %d",
			row, endsWith.Amount, free.Amount, lasts, perDay.Amount, wantEndsWith, wantFree, wantLasts, wantPerDay)
	}
	// Check conservation and PerDay never overpromises.
	if spentM.Amount+leftM.Amount != limitM.Amount {
		t.Fatalf("row %d: spent + left != limit", row)
	}
	if free.Amount <= 0 && perDay.Amount != 0 {
		t.Fatalf("row %d: negative/zero free produced non-zero perDay %d", row, perDay.Amount)
	}
	if free.Amount > 0 && perDay.Amount*int64(daysLeft+1) > free.Amount {
		t.Fatalf("row %d: perDay*days (%d) > free (%d)", row, perDay.Amount*int64(daysLeft+1), free.Amount)
	}

	// Verify real picture.runsOutAfter on the exact calendar grid (today 12:00 UTC -> today+daysLeft+1 00:00 UTC).
	today := time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)
	from := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	to := today.AddDate(0, 0, daysLeft+1)
	now := today.Add(12 * time.Hour)

	var recs []domain.Recurring
	var open []budgeting.CommittedItem
	addBill := func(id string, amt int64, due time.Time, smoothed bool) {
		if amt == 0 {
			return
		}
		recs = append(recs, domain.Recurring{
			ID: id, Label: id, Amount: money.New(-amt, "USD"),
			Cadence: domain.CadenceMonthly, NextDue: due, SmoothIntoBudgets: smoothed,
		})
		open = append(open, budgeting.CommittedItem{
			RecurringID: id, Label: id, Amount: money.New(amt, "USD"), Due: due, Smoothed: smoothed,
		})
	}
	addBill("late", bLate, time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC), false)
	addBill("b1", b1, today.AddDate(0, 0, 2), false)
	addBill("b2", b2, today.AddDate(0, 0, 8), false)
	addBill("smooth", bSmooth, today.AddDate(0, 4, 0), true)

	pic := picture{
		calendar: calendar{now: now, base: "USD"},
		from:     from,
		to:       to,
		figures:  budgeting.ViewInput{Recurring: recs},
	}
	w := Whole{
		Limit: kernel.Total{Amount: limitM},
		Spent: kernel.Total{Amount: spentM},
		Left:  kernel.Total{Amount: leftM},
		Bills: kernel.Total{Amount: billsM},
		Lasts: lasts,
	}
	var gotRO time.Time
	if !w.Lasts {
		gotRO, err = pic.runsOutAfter(w, budgeting.Pace{Projected: projM}, open, pbtM)
		if err != nil {
			t.Fatalf("row %d: runsOutAfter: %v", row, err)
		}
	}
	if !gotRO.IsZero() != wantHasRO {
		t.Fatalf("row %d: RunsOut = %v, want has=%v (offset=%d)", row, gotRO, wantHasRO, wantRO)
	}
	if wantHasRO {
		wantDay := today.AddDate(0, 0, wantRO)
		if !gotRO.Equal(wantDay) {
			t.Fatalf("row %d: RunsOut = %v, want %v (offset %d)", row, gotRO, wantDay, wantRO)
		}
	}
}

func checkWholeLimitPeriodsVector(t *testing.T, row int, v []int64) {
	t.Helper()
	planned := v[1]
	b0, c0, hasC0, ov0, pd0 := v[2], v[3], v[4] == 1, int(v[5]), int(v[6])
	b1, c1, ov1, pd1 := v[7], v[8], int(v[9]), int(v[10])
	b2, c2, ov2, pd2 := v[11], v[12], int(v[13]), int(v[14])
	wantLimit := v[15]

	// Construct 3 contiguous periods overlapping [viewFrom, viewTo) with exact overlap/period lengths.
	viewFrom := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	p0Start := viewFrom.AddDate(0, 0, -(pd0 - ov0))
	p0End := p0Start.AddDate(0, 0, pd0)
	p1Start := p0End
	p1End := p1Start.AddDate(0, 0, pd1)
	p2Start := p1End
	p2End := p2Start.AddDate(0, 0, pd2)
	viewTo := p2Start.AddDate(0, 0, ov2)
	if ov1 != pd1 {
		t.Fatalf("row %d: expected full middle period", row)
	}

	e0, err := periodExtra(b0, "USD", money.New(c0, "USD"), hasC0, true, p0Start, p0End, viewFrom, viewTo)
	if err != nil {
		t.Fatalf("row %d p0: %v", row, err)
	}
	e1, err := periodExtra(b1, "USD", money.New(c1, "USD"), true, false, p1Start, p1End, viewFrom, viewTo)
	if err != nil {
		t.Fatalf("row %d p1: %v", row, err)
	}
	e2, err := periodExtra(b2, "USD", money.New(c2, "USD"), true, false, p2Start, p2End, viewFrom, viewTo)
	if err != nil {
		t.Fatalf("row %d p2: %v", row, err)
	}
	got := planned + e0.Amount + e1.Amount + e2.Amount
	if got != wantLimit {
		t.Fatalf("row %d: wholeLimit = %d, want %d (e0=%d e1=%d e2=%d)", row, got, wantLimit, e0.Amount, e1.Amount, e2.Amount)
	}
}

// budgetsWholeVectors is a verbatim copy of formal/lean/vectors/budgets-whole.tsv (176 rows).
const budgetsWholeVectors = `0	160000	122000	0	5000	0	0	0	145000	13	38000	5000	33000	2357	15000	1	0	0
0	160000	150000	0	5000	0	0	0	180000	13	10000	5000	5000	357	-20000	0	1	3
0	160000	160001	0	5000	0	0	0	200000	13	-1	5000	-5001	0	-40000	0	1	0
0	5000	0	6000	0	0	0	0	6000	13	5000	6000	-1000	0	-1000	0	1	0
0	5000	0	0	0	6000	0	0	6000	13	5000	6000	-1000	0	-1000	0	1	8
0	130000	0	0	0	0	0	110000	110000	5	130000	0	20000	3333	20000	1	0	0
0	130000	0	0	30000	0	1000	110000	141000	5	130000	31000	-11000	0	-11000	0	1	2
0	10000	8000	0	0	0	3000	0	11000	13	2000	3000	-1000	0	-1000	0	0	0
0	10000	10000	0	0	0	0	0	10000	0	0	0	0	0	0	1	0	0
0	10000	9999	0	0	0	0	0	9999	0	1	0	1	1	1	1	0	0
0	10000	5000	5000	0	0	0	0	10000	13	5000	5000	0	0	0	1	0	0
0	10000	5000	6000	0	0	0	0	11000	13	5000	6000	-1000	0	-1000	0	1	0
0	25502	185	0	183	0	0	1	6949	13	25317	183	25133	1795	18553	1	0	0
0	831	2	0	0	7	0	0	350	14	829	7	822	54	481	1	0	0
0	107	57190	0	5	0	3	0	57199	13	-57083	8	-57091	0	-57092	0	1	0
0	101	5792	0	0	0	157	0	5960	16	-5691	157	-5848	0	-5859	0	1	0
0	2376	35	0	0	3809	0	0	4707	17	2341	3809	-1468	0	-2331	0	1	8
0	9678	105	0	40	0	0	0	130165	10	9573	40	9533	866	-120487	0	1	1
0	1012	22799	0	0	0	0	0	45849	15	-21787	0	-21787	0	-44837	0	1	0
0	103	82	17	0	0	0	0	432	18	21	17	4	0	-329	0	1	0
0	113	130284	619	2	1386	0	0	132778	11	-130171	2007	-132178	0	-132665	0	1	0
0	4399	26186	0	0	0	71	0	85462	14	-21787	71	-21858	0	-81063	0	1	0
0	293	1	192	0	190	0	0	2235	17	292	382	-90	0	-1942	0	1	1
0	100	48311	0	0	0	0	19	48332	14	-48211	0	-48230	0	-48232	0	1	0
0	100	1463	0	0	0	0	0	1641	17	-1363	0	-1363	0	-1541	0	1	0
0	101	19728	0	0	0	0	0	19739	16	-19627	0	-19627	0	-19638	0	1	0
0	2531	62	0	0	892	3	0	9142	9	2469	895	1574	157	-6611	0	1	3
0	2408	3	0	0	1	0	0	20354	18	2405	1	2404	126	-17946	0	1	2
0	9037	178280	1511	0	230	1637	0	181658	15	-169243	3378	-172621	0	-172621	0	1	0
0	500	0	0	526	1	0	0	1562	12	500	527	-27	0	-1062	0	1	2
0	101	5004	0	0	0	0	8	5012	15	-4903	0	-4911	0	-4911	0	1	0
0	111	242602	2346	0	0	7	0	244993	18	-242491	2353	-244844	0	-244882	0	1	0
0	456	5860	0	34	22369	0	607	67749	11	-5404	22403	-28414	0	-67293	0	1	0
0	129	348	0	0	0	0	0	947	12	-219	0	-219	0	-818	0	1	0
0	339	4206	0	4	235	1643	0	26929	11	-3867	1882	-5749	0	-26590	0	1	0
0	198	0	0	0	0	0	0	92	14	198	0	198	13	106	1	0	0
0	114	31053	0	0	0	0	0	31053	17	-30939	0	-30939	0	-30939	0	1	0
0	9519	74	0	1352	0	0	0	16599	12	9445	1352	8093	622	-7080	0	1	7
0	333	0	0	0	0	0	0	867	17	333	0	333	18	-534	0	1	7
0	100	27	2	0	0	0	23	115018	18	73	2	48	2	-114918	0	1	0
0	23790	160265	0	263	0	0	0	160528	11	-136475	263	-136738	0	-136738	0	1	0
0	51282	365	0	2155	0	0	9	26697	12	50917	2155	48753	3750	24585	1	0	0
0	103	6783	0	125	23292	0	0	30210	13	-6680	23417	-30097	0	-30107	0	1	0
0	101	7052	0	1675	10	0	0	8740	10	-6951	1685	-8636	0	-8639	0	1	0
0	100	3	0	0	0	952	0	961	15	97	952	-855	0	-861	0	0	0
0	3710	9113	0	0	0	0	0	9113	18	-5403	0	-5403	0	-5403	0	1	0
0	122	501	5	3316	19	0	17	4610	9	-379	3340	-3736	0	-4488	0	1	0
0	1422	23209	40	0	38	0	0	46747	18	-21787	78	-21865	0	-45325	0	1	0
0	71212	0	0	0	0	0	1	4	15	71212	0	71211	4450	71208	1	0	0
0	104	39651	0	0	1	0	0	39746	14	-39547	1	-39548	0	-39642	0	1	0
0	309	0	0	0	2	0	4	337	15	309	2	303	18	-28	0	1	14
0	105	53669	0	0	0	0	0	53701	18	-53564	0	-53564	0	-53596	0	1	0
0	74423	2	0	209	0	3	0	219	13	74421	212	74209	5300	74204	1	0	0
0	131	670	0	0	0	0	26	1617	14	-539	0	-565	0	-1486	0	1	0
0	1080	4	15059	82	0	0	0	24952	11	1076	15141	-14065	0	-23872	0	1	0
0	39640	0	3	0	0	0	7	17	18	39640	3	39630	2085	39623	1	0	0
0	164	0	62	9661	0	0	59	9808	11	164	9723	-9618	0	-9644	0	1	2
0	62019	0	0	92	18395	1	0	18489	12	62019	18488	43531	3348	43530	1	0	0
0	27624	0	0	2	16769	0	0	16773	13	27624	16771	10853	775	10851	1	0	0
0	814	10	0	0	0	0	0	13647	16	804	0	804	47	-12833	0	1	1
0	12439	178	0	12465	48	7087	46	37917	9	12261	19600	-7385	0	-25478	0	1	2
0	476	3	0	12790	53	0	115	14995	10	473	12843	-12485	0	-14519	0	1	2
0	104	163	0	1	0	0	0	1346	13	-59	1	-60	0	-1242	0	1	0
0	128	155	1562	0	0	13976	0	16099	16	-27	15538	-15565	0	-15971	0	1	0
0	100	15504	0	0	13	0	0	15528	15	-15404	13	-15417	0	-15428	0	1	0
0	163	126	0	0	0	0	4090	9713	18	37	0	-4053	0	-9550	0	1	0
0	108	55	0	0	3124	0	0	4381	17	53	3124	-3071	0	-4273	0	1	1
0	129	0	0	26	11929	25	0	15843	10	129	11980	-11851	0	-15714	0	1	0
0	160	260475	3834	122	14841	3960	0	283350	9	-260315	22757	-283072	0	-283190	0	1	0
0	12074	70	0	0	0	0	450	18249	18	12004	0	11554	608	-6175	0	1	12
0	104	0	386	2	0	0	0	642	13	104	388	-284	0	-538	0	1	0
0	100	320	0	0	0	828	0	1151	14	-220	828	-1048	0	-1051	0	1	0
0	3006	25	0	984	3	0	5	62925	9	2981	987	1989	198	-59919	0	1	0
0	29384	227	0	1	0	3	0	35269	10	29157	4	29153	2650	-5885	0	1	9
0	63089	396	0	0	1	0	0	400	17	62693	1	62692	3482	62689	1	0	0
0	128	187	0	0	0	0	0	3953	18	-59	0	-59	0	-3825	0	1	0
0	114	333	0	4	1483	11082	0	14510	11	-219	12569	-12788	0	-14396	0	1	0
0	270	1	0	7	0	0	0	44	10	269	7	262	23	226	1	0	0
0	3193	20885	0	0	18	0	0	42039	9	-17692	18	-17710	0	-38846	0	1	0
0	1382	1	0	0	127	0	0	23548	16	1381	127	1254	73	-22166	0	1	1
0	161	0	315	2	1081	0	0	4653	9	161	1398	-1237	0	-4492	0	1	0
0	100	5	0	0	0	0	0	13	18	95	0	95	5	87	1	0	0
0	175238	2	0	160	1	0	0	176	9	175236	161	175075	17507	175062	1	0	0
0	108	120263	0	0	5701	964	0	126994	14	-120155	6665	-126820	0	-126886	0	1	0
0	100	3912	0	0	0	0	0	3913	15	-3812	0	-3812	0	-3813	0	1	0
0	100	1089	0	0	0	0	0	1118	18	-989	0	-989	0	-1018	0	1	0
0	220	887	2	1653	4	0	0	2660	11	-667	1659	-2326	0	-2440	0	1	0
0	229	0	0	510	0	16125	0	17142	12	229	16635	-16406	0	-16913	0	1	2
0	4156	23	0	0	0	0	0	1641	15	4133	0	4133	258	2515	1	0	0
0	100	4	0	762	1	0	0	790	10	96	763	-667	0	-690	0	1	2
0	101	13080	151	7	918	5	7828	21992	13	-12979	1081	-21888	0	-21891	0	1	0
0	1989	0	0	0	0	0	0	40411	18	1989	0	1989	104	-38422	0	1	1
0	27761	396	12	3211	0	0	0	3626	9	27365	3223	24142	2414	24135	1	0	0
0	116	47	0	19757	0	0	171	20785	12	69	19757	-19859	0	-20669	0	1	0
0	100	1226	73	0	0	0	70	1370	15	-1126	73	-1269	0	-1270	0	1	0
0	577	0	0	90	24025	856	0	32738	12	577	24971	-24394	0	-32161	0	1	1
0	101	12	0	0	585	0	0	796	17	89	585	-496	0	-695	0	1	8
0	724	3055	0	14062	0	0	107	20530	12	-2331	14062	-16500	0	-19806	0	1	0
0	119797	272	15	5134	14	1	0	5447	11	119525	5164	114361	9530	114350	1	0	0
0	55435	6	0	0	0	0	34	73	18	55429	0	55395	2915	55362	1	0	0
0	110	57	0	13624	0	0	0	13989	13	53	13624	-13571	0	-13879	0	1	2
0	4726	26513	0	656	0	0	0	27169	12	-21787	656	-22443	0	-22443	0	1	0
0	103	12462	0	0	300	0	1066	13837	17	-12359	300	-13725	0	-13734	0	1	0
0	101	23604	0	51	0	0	0	23670	10	-23503	51	-23554	0	-23569	0	1	0
0	100	25	0	1080	7	0	0	1164	11	75	1087	-1012	0	-1064	0	1	2
0	909	168	0	7	294	5797	3108	26177	12	741	6098	-8465	0	-25268	0	1	0
0	7054	169	1576	0	0	6	0	14459	15	6885	1582	5303	331	-7405	0	1	6
0	8606	186	57	0	0	54	0	47326	14	8420	111	8309	553	-38720	0	1	3
0	1620	47	239	14	3053	0	0	31108	9	1573	3306	-1733	0	-29488	0	1	0
0	7917	46089	0	0	0	0	0	46089	16	-38172	0	-38172	0	-38172	0	1	0
0	104	42564	0	322	0	0	0	42949	11	-42460	322	-42782	0	-42845	0	1	0
0	271	15914	0	10536	40	0	0	42655	12	-15643	10576	-26219	0	-42384	0	1	0
1	10000	2500	4000	1	31	31	0	0	7	7	0	0	7	7	16500
1	30000	1000	500	1	4	7	2000	9999	7	7	3000	8888	3	7	34143
1	30000	0	0	0	7	7	0	7777	7	7	0	6666	7	7	30000
1	30000	-500	-200	1	5	7	1000	500	7	7	-300	400	2	7	30414
1	108	151	-1514	1	4	7	-1899	37	7	7	-1996	3	5	7	-3996
1	100	-1997	-1998	1	5	7	-1999	5632	7	7	943	255	6	7	-3945
1	100	-1964	-1996	0	6	7	-1997	0	7	7	8273	1440	5	7	2329
1	7261	-2000	-217	1	2	7	5287	502	7	7	-1883	116	2	7	11377
1	131	-1522	-1907	0	5	7	-1972	11	7	7	-1997	0	1	7	-3213
1	100	-2000	-1999	0	5	7	-2000	757	7	7	-1884	500	2	7	-3867
1	1329	-1924	-1988	0	7	7	-1989	2	7	7	-2000	1480	5	7	-4013
1	341	-2000	13343	1	2	7	-1634	749	7	7	-1892	44	5	7	597
1	100033	1036	-1653	0	3	7	-1781	26	7	7	-1991	0	5	7	97274
1	104	-2000	5538	1	5	7	-1247	112	7	7	-1889	15	4	7	305
1	95923	-1538	-1987	0	1	7	-1988	3	7	7	-2000	14154	1	7	93429
1	100	-1785	-1913	1	2	7	-1978	5	7	7	-2000	4691	2	7	-3506
1	102	-1914	-1787	1	3	7	-1980	3	7	7	-1998	0	6	7	-5177
1	1213	-1784	-1977	0	7	7	-1993	2	7	7	12293	3412	2	7	948
1	101	-2000	-2000	0	5	7	7403	570	7	7	-1559	56	7	7	4516
1	536	-1999	1763	0	1	7	-926	433	7	7	-1952	15	6	7	-2349
1	227	-1938	-1987	0	1	7	-1999	0	7	7	-341	1018	1	7	-2098
1	305	-1924	-1925	1	5	7	-1990	1	7	7	-1999	3528	4	7	-5576
1	11089	-1892	-1957	0	1	7	-1990	0	7	7	-2000	3048	4	7	7686
1	12077	-904	-1545	0	6	7	-1674	69	7	7	-1996	4	4	7	8487
1	103	-1798	-1927	0	6	7	-1991	0	7	7	-1999	4166	4	7	-4571
1	100	-542	-1695	1	4	7	-1952	47	7	7	-1994	0	3	7	-3985
1	50262	-1631	-1248	0	4	7	-1888	15	7	7	-1994	1	3	7	46587
1	101	-2000	-1999	1	3	7	13895	918	7	7	-1723	148	7	7	10559
1	4050	-739	-1379	0	6	7	-1764	107	7	7	-1990	1	3	7	800
1	147	-1994	-1999	0	6	7	2524	1835	7	7	-1829	42	1	7	701
1	100	-2000	-689	0	6	7	-1330	29	7	7	-1844	27	3	7	-3734
1	66510	-1991	-2000	1	7	7	-2000	2407	7	7	-234	101	5	7	60352
1	105	-1012	-1909	0	7	7	-1974	1	7	7	-1999	15192	4	7	-4023
1	11529	-2000	-2000	0	4	7	1363	674	7	7	-1967	32	4	7	10625
1	100	-1999	186	0	5	7	1593	905	7	7	-1992	7	4	7	-873
1	101	-1938	-1939	1	6	7	-1972	0	7	7	-2000	8378	5	7	-6623
1	174	-1926	-1991	0	2	7	-2000	1	7	7	-2000	1862	4	7	-3519
1	173598	-2000	-1816	1	4	7	-1433	438	7	7	-1946	5	1	7	169706
1	38893	-712	-1353	0	7	7	-1994	5	7	7	-1995	0	3	7	35332
1	100	4107	-630	1	5	7	-1782	89	7	7	-1976	7	7	7	-1174
1	100	-1957	-1990	0	1	7	-1999	0	7	7	10327	1446	3	7	2247
1	101	6016	-769	1	5	7	-1410	205	7	7	-1988	12	1	7	2155
1	16143	-1990	-1999	0	4	7	-2000	5288	7	7	-1449	422	6	7	11764
1	106	-779	-1932	0	1	7	-1933	2	7	7	-1998	1	3	7	-2794
1	152	-1053	-1694	0	4	7	-1951	16	7	7	-1993	1	7	7	-4394
1	114	-1995	-2000	0	7	7	11579	2698	7	7	-1990	137	6	7	7992
1	2858	-1995	-1995	0	3	7	-2000	8387	7	7	-398	961	5	7	-281
1	8995	-2000	1518	1	6	7	-1171	188	7	7	-1941	26	7	7	5470
1	107	-1978	-1995	0	5	7	-1999	0	7	7	643	978	3	7	-3029
1	5177	-1980	-1997	1	7	7	-2000	2514	7	7	1921	208	5	7	572
1	2387	-1890	-1891	0	4	7	-1988	3	7	7	-1999	2538	1	7	-967
1	21937	-1987	-1988	1	3	7	-1997	0	7	7	-1799	1608	3	7	17465
1	558	-1927	-1992	0	3	7	-1993	0	7	7	3446	2757	4	7	-292
1	175	-1670	-1799	1	3	7	-1928	7	7	7	-1993	0	7	7	-5233
1	28637	-1944	-1977	0	2	7	-1998	0	7	7	4900	116	6	7	30284
1	24600	3427	-1310	1	5	7	-1951	48	7	7	-2000	7	6	7	22447
1	3556	-1969	-1998	0	3	7	-2000	9084	7	7	-1748	123	4	7	-287
1	119	-1918	-1983	1	1	7	-2000	3	7	7	7807	7118	2	7	-207
1	100	-1625	-1754	1	2	7	-1979	4	7	7	-2000	13043	5	7	-4273
1	16218	-1947	-1995	1	7	7	-2000	0	7	7	674	1009	3	7	10565
1	113	-1700	-1957	1	6	7	-1990	2	7	7	-2000	168	5	7	-6441
1	7669	-1216	-1857	1	4	7	-1986	13	7	7	-1999	0	4	7	2785
1	100	-1937	-1986	0	5	7	-2000	0	7	7	-1812	571	7	7	-5096
1	6333	1544	-1145	0	3	7	-1786	22	7	7	-1995	4	2	7	4639`
