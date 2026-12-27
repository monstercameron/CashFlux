// SPDX-License-Identifier: MIT

package budgets_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestBudgetsClosingAndLeftoverMatchProvedModel compares budgets.API.Leftover,
// MoveLeftover (+ Undo), Closing, and CopyRaises (+ Undo) against
// formal/lean/CashFlux/BudgetsClosing.lean via formal/lean/vectors/budgets-closing.tsv.
func TestBudgetsClosingAndLeftoverMatchProvedModel(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(budgetsClosingVectors), "\n")
	if len(lines) < 130 {
		t.Fatalf("budgets-closing.tsv has only %d lines, want >= 130", len(lines))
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
			checkSweepVector(t, idx+1, v)
		case 1:
			checkClosingVector(t, idx+1, v)
		default:
			t.Fatalf("line %d: unknown kind %d", idx+1, v[0])
		}
	}
}

func checkSweepVector(t *testing.T, row int, v []int64) {
	t.Helper()
	en, pl := v[1] == 1, v[2] == 1
	r1, r2 := v[3], v[4]
	b2Sav, b2Roll, b2Wk, b2Env, b2Miss := v[5] == 1, v[6] == 1, v[7] == 1, v[8] == 1, v[9] == 1
	bal, ear := v[10], v[11]
	wantOK, wantFound, wantAmt, wantEarAfter, wantRoomAfter := v[12] == 1, v[13], v[14], v[15], v[16]

	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
		domain.Category{ID: "c0", Name: "C0", Kind: domain.KindExpense},
	)
	savAcc := domain.Account{
		ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset,
		Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(bal),
	}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
		savAcc,
	)
	const baseLim int64 = 100000
	b1 := domain.Budget{ID: "b1", Name: "b1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(baseLim)}
	b2 := domain.Budget{ID: "b2", Name: "b2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(baseLim)}
	if b2Sav {
		b2.Direction = domain.DirectionSave
	}
	if b2Roll {
		b2.Rollover, b2.RolloverStart = true, date(time.February, 1)
	}
	if b2Wk {
		b2.Period = domain.PeriodWeekly
	}
	if b2Env {
		b2.Methodology = string(budgeting.MethodEnvelope)
	}
	if b2Miss {
		b2.Limit = money.New(baseLim, "PLN")
	}
	kerneltest.Seed(t, f, kernel.Budgets, b1, b2)

	// Seed a Feb 1 transaction so February is recorded as a whole month, plus spending producing r1 and r2.
	txns := []domain.Transaction{spend("t0", "c0", date(time.February, 1), 1)}
	if sp1 := baseLim - r1; sp1 > 0 {
		txns = append(txns, spend("s1", "c1", date(time.February, 10), sp1))
	}
	if !b2Miss {
		if sp2 := baseLim - r2; sp2 > 0 {
			txns = append(txns, spend("s2", "c2", date(time.February, 10), sp2))
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	trip := domain.Goal{ID: "trip", Name: "Trip", AccountID: "savings", TargetAmount: usd(1000000)}
	if ear > 0 {
		trip.Allocations = []domain.GoalAllocation{{AccountID: "savings", Amount: usd(ear)}}
	}
	kerneltest.Seed(t, f, kernel.Goals, trip)
	savePrefs(t, f, fmt.Sprintf(`{"budgetRolloverLeftover":%t}`, pl))
	if en {
		if _, err := api.SetLeftoverRule(t.Context(), budgets.LeftoverRule{On: true, GoalID: "trip", BudgetIDs: []string{"b1", "b2"}}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := api.Leftover(t.Context(), "")
	if !wantOK {
		if !slices.Equal(codes(err), []string{budgets.ProblemLeftoverRate}) {
			t.Fatalf("row %d: err = %v, want %s", row, err, budgets.ProblemLeftoverRate)
		}
		return
	}
	if err != nil {
		t.Fatalf("row %d: unexpected Leftover err: %v", row, err)
	}
	if got.Found.Amount != wantFound || got.Amount.Amount != wantAmt {
		t.Fatalf("row %d: Found=%d Amount=%d, want %d %d", row, got.Found.Amount, got.Amount.Amount, wantFound, wantAmt)
	}
	// Verify per-budget amounts sum to Found and never exceed positive remaining.
	var sumBudgets int64
	for _, b := range got.Budgets {
		if b.Amount.Amount < 0 {
			t.Fatalf("row %d: budget %s negative leftover %d", row, b.ID, b.Amount.Amount)
		}
		sumBudgets += b.Amount.Amount
	}
	if sumBudgets != got.Found.Amount {
		t.Fatalf("row %d: budget leftovers sum=%d != Found=%d", row, sumBudgets, got.Found.Amount)
	}
	if got.Due && got.Amount.IsPositive() {
		beforeDump := setAside(t, f)
		rec, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: got.Month, Amount: got.Amount})
		if err != nil {
			t.Fatalf("row %d: MoveLeftover: %v", row, err)
		}
		if after := setAside(t, f); after != wantEarAfter {
			t.Fatalf("row %d: earmarked after move = %d, want %d", row, after, wantEarAfter)
		}
		allGoals := kerneltest.All(t, f, kernel.Goals)
		roomAfter, err := goals.EarmarkRoom(savAcc, usd(bal), allGoals, currency.Rates{Base: "USD"})
		if err != nil || roomAfter.Amount != wantRoomAfter {
			t.Fatalf("row %d: room after move = %v (%v), want %d", row, roomAfter, err, wantRoomAfter)
		}
		// Undo must restore exact prior earmark total and re-enable Leftover.
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatalf("row %d: Undo MoveLeftover: %v", row, err)
		}
		if restored := setAside(t, f); restored != beforeDump {
			t.Fatalf("row %d: earmarked after undo = %d, want %d", row, restored, beforeDump)
		}
		afterUndo, err := api.Leftover(t.Context(), "")
		if err != nil || !afterUndo.Due || afterUndo.Amount != got.Amount || afterUndo.Found != got.Found {
			t.Fatalf("row %d: Leftover after undo = %+v (%v), want %+v", row, afterUndo, err, got)
		}
	}
}

func checkClosingVector(t *testing.T, row int, v []int64) {
	t.Helper()
	r1, r2, b2Valid, r3Sav := v[1], v[2], v[3] == 1, v[4]
	lastTop, nextBoost, nextTop := v[5], v[6], v[7]
	wantOver, wantLeft, wantMiss, wantCopied, wantNextBoost := v[8], v[9], v[10] == 1, v[11], v[12]

	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
		domain.Category{ID: "c3", Name: "C3", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
	)
	const baseLim int64 = 50000
	b1 := domain.Budget{
		ID: "b1", Name: "b1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: usd(baseLim),
		PeriodBoosts: map[string]int64{}, PeriodTopups: map[string]int64{},
	}
	if lastTop > 0 {
		b1.PeriodBoosts["2026-02-01"] = lastTop
		b1.PeriodTopups["2026-02-01"] = lastTop
	}
	if nextBoost > 0 {
		b1.PeriodBoosts["2026-03-01"] = nextBoost
	}
	if nextTop > 0 {
		b1.PeriodTopups["2026-03-01"] = nextTop
	}
	b2Cur := "USD"
	if !b2Valid {
		b2Cur = "PLN"
	}
	b2 := domain.Budget{ID: "b2", Name: "b2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: money.New(baseLim, b2Cur)}
	b3 := domain.Budget{ID: "b3", Name: "b3", CategoryID: "c3", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: usd(baseLim)}
	kerneltest.Seed(t, f, kernel.Budgets, b1, b2, b3)

	var txns []domain.Transaction
	if sp1 := baseLim + lastTop - r1; sp1 > 0 {
		txns = append(txns, spend("s1", "c1", date(time.February, 10), sp1))
	}
	if b2Valid {
		if sp2 := baseLim - r2; sp2 > 0 {
			txns = append(txns, spend("s2", "c2", date(time.February, 10), sp2))
		}
	}
	if sp3 := baseLim - r3Sav; sp3 > 0 {
		txns = append(txns, spend("s3", "c3", date(time.February, 10), sp3))
	}
	if len(txns) > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, txns...)
	}

	got, err := api.Closing(t.Context(), date(time.February, 15), "")
	if err != nil {
		t.Fatalf("row %d: Closing: %v", row, err)
	}
	if got.OverTotal.Amount.Amount != wantOver || got.Left.Amount.Amount != wantLeft {
		t.Fatalf("row %d: Closing Over=%d Left=%d, want %d %d", row, got.OverTotal.Amount.Amount, got.Left.Amount.Amount, wantOver, wantLeft)
	}
	if (!got.OverTotal.Complete()) != wantMiss || (!got.Left.Complete()) != wantMiss {
		t.Fatalf("row %d: Closing Missing over=%v left=%v, want miss=%v", row, got.OverTotal.Missing, got.Left.Missing, wantMiss)
	}
	var gotRaise int64
	for _, r := range got.Raises {
		if r.ID == "b1" {
			gotRaise = r.Amount.Amount
		}
	}
	if gotRaise != wantCopied {
		t.Fatalf("row %d: Raises[b1] = %d, want %d", row, gotRaise, wantCopied)
	}
	// Apply CopyRaises, check idempotence, then Undo and verify exact restoration.
	rec, err := api.CopyRaises(t.Context(), date(time.February, 15), []string{"b1"})
	if err != nil {
		t.Fatalf("row %d: CopyRaises: %v", row, err)
	}
	b1After := stored(t, f, "b1")
	if b1After.PeriodBoost(date(time.March, 1)) != wantNextBoost {
		t.Fatalf("row %d: March boost after CopyRaises = %d, want %d", row, b1After.PeriodBoost(date(time.March, 1)), wantNextBoost)
	}
	rec2, err := api.CopyRaises(t.Context(), date(time.February, 15), []string{"b1"})
	if err != nil || rec2.Changed() {
		t.Fatalf("row %d: second CopyRaises changed=%v err=%v, want idempotent", row, rec2.Changed(), err)
	}
	if rec.Changed() {
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatalf("row %d: Undo CopyRaises: %v", row, err)
		}
		b1Undo := stored(t, f, "b1")
		if b1Undo.PeriodBoost(date(time.March, 1)) != nextBoost || b1Undo.PeriodTopups["2026-03-01"] != nextTop {
			t.Fatalf("row %d: after Undo boost=%d topup=%d, want %d %d",
				row, b1Undo.PeriodBoost(date(time.March, 1)), b1Undo.PeriodTopups["2026-03-01"], nextBoost, nextTop)
		}
	}
}

// TestAdjustPreviewAddUpMatchesModel checks AdjustPreview.addUp against the
// previewTotals theorems in formal/lean/CashFlux/BudgetsClosing.lean: matching
// currency and period conserve deltas, while any mismatch withholds totals.
func TestAdjustPreviewAddUpMatchesModel(t *testing.T) {
	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b1", Name: "B1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(40000)},
		domain.Budget{ID: "b2", Name: "B2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(60000)},
	)
	same, err := api.AdjustPreview(t.Context(), budgets.Adjustment{Hundredths: 1000})
	if err != nil {
		t.Fatalf("AdjustPreview matching: %v", err)
	}
	if same.Before == nil || same.After == nil {
		t.Fatalf("matching preview totals nil: %+v", same)
	}
	var sumBefore, sumAfter, sumDelta int64
	for _, ch := range same.Changes {
		sumBefore += ch.Before.Amount
		sumAfter += ch.After.Amount
		sumDelta += ch.After.Amount - ch.Before.Amount
	}
	if same.Before.Amount != sumBefore || same.After.Amount != sumAfter || same.After.Amount-same.Before.Amount != sumDelta {
		t.Fatalf("preview totals broke conservation: Before=%d After=%d sumBefore=%d sumAfter=%d sumDelta=%d",
			same.Before.Amount, same.After.Amount, sumBefore, sumAfter, sumDelta)
	}

	f2 := kerneltest.New(t)
	api2 := budgets.New(f2.Kernel)
	kerneltest.Seed(t, f2, kernel.Categories,
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c3", Name: "C3", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f2, kernel.Budgets,
		domain.Budget{ID: "b1", Name: "B1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(40000)},
		domain.Budget{ID: "b3", Name: "B3", CategoryID: "c3", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodWeekly, Limit: usd(20000)},
	)
	mixed, err := api2.AdjustPreview(t.Context(), budgets.Adjustment{Hundredths: 1000})
	if err != nil {
		t.Fatalf("AdjustPreview mixed period: %v", err)
	}
	if mixed.Before != nil || mixed.After != nil {
		t.Fatalf("mixed-period preview must withhold totals, got Before=%v After=%v", mixed.Before, mixed.After)
	}
}

// budgetsClosingVectors is a verbatim copy of formal/lean/vectors/budgets-closing.tsv (138 rows).
const budgetsClosingVectors = `0	1	0	40000	10000	0	0	0	0	0	100000	0	1	50000	50000	50000	50000
0	1	0	40000	10000	0	0	0	0	0	12000	0	1	50000	12000	12000	0
0	1	0	40000	10000	0	0	0	0	0	100000	90000	1	50000	10000	100000	0
0	1	0	40000	10000	0	0	0	0	0	50000	50000	1	50000	0	50000	0
0	1	0	40000	-5000	0	0	0	0	0	100000	0	1	40000	40000	40000	60000
0	1	0	-3000	-2000	0	0	0	0	0	100000	0	1	0	0	0	100000
0	1	0	40000	10000	1	0	0	0	0	100000	0	1	40000	40000	40000	60000
0	1	0	40000	10000	0	1	0	0	0	100000	0	1	40000	40000	40000	60000
0	1	0	40000	10000	0	0	1	0	0	100000	0	1	40000	40000	40000	60000
0	1	0	40000	10000	0	0	0	1	0	100000	0	1	40000	40000	40000	60000
0	1	0	40000	10000	0	0	0	0	1	100000	0	0	0	0	0	100000
0	0	0	40000	10000	0	0	0	0	0	100000	0	1	0	0	0	100000
0	1	1	40000	10000	0	0	0	0	0	100000	0	1	0	0	0	100000
0	1	0	-5000	-4921	0	0	1	0	0	18382	3406	1	0	0	3406	14976
0	1	0	-4986	-3067	0	0	1	0	0	1292	49803	1	0	0	49803	0
0	1	0	-5000	-5000	0	0	0	0	0	27583	318	1	0	0	318	27265
0	1	0	-4999	-5000	0	0	0	1	0	31	2686	1	0	0	2686	0
0	0	0	-3346	-3987	0	0	0	0	0	372	3	1	0	0	3	369
0	1	0	10496	-5000	1	0	0	1	1	1926	5	1	10496	1921	1926	0
0	1	0	2255	56910	0	0	0	0	1	341	20	0	0	0	20	321
0	1	0	-4193	-2786	0	0	0	0	0	37	0	1	0	0	0	37
0	0	0	-4442	5157	1	0	0	0	0	15660	3	1	0	0	3	15657
0	1	0	-4497	-3090	0	0	0	0	1	53	0	0	0	0	0	53
0	1	0	-4991	-4928	0	0	0	0	0	8	71	1	0	0	71	0
0	1	0	-452	-3141	0	0	0	0	0	7362	1	1	0	0	1	7361
0	1	0	41236	-4999	1	0	0	0	0	8090	25	1	41236	8065	8090	0
0	1	0	-3161	6438	1	0	0	0	0	557	13	1	0	0	13	544
0	1	0	3284	-4999	0	0	0	0	0	2	89	1	3284	0	89	0
0	1	0	31556	-5000	0	0	0	0	0	47563	74	1	31556	31556	31630	15933
0	1	0	-4996	-4997	0	0	1	0	0	3	1314	1	0	0	1314	0
0	1	0	-4931	-4548	0	0	0	0	0	3	1730	1	0	0	1730	0
0	1	0	-5000	-4998	0	0	0	0	0	43665	17	1	0	0	17	43648
0	1	1	-4980	-4885	0	0	1	0	0	2	10994	1	0	0	10994	0
0	1	0	-4999	-4990	1	0	0	0	0	9	1000	1	0	0	1000	0
0	1	0	-4861	-2941	1	1	0	0	1	15754	1	1	0	0	1	15753
0	1	0	-4694	-3799	0	0	0	0	0	2609	0	1	0	0	0	2609
0	1	0	-4953	-4570	0	0	0	0	1	0	24749	0	0	0	24749	0
0	0	0	-1844	20043	1	0	0	0	0	14162	17	1	0	0	17	14145
0	1	0	-5000	-4993	0	0	0	0	0	22	277	1	0	0	277	0
0	0	0	-4938	-4299	0	0	1	0	1	12	38331	1	0	0	38331	0
0	1	0	1833	-5000	1	1	0	0	0	1456	47	1	1833	1409	1456	0
0	0	0	-5000	-4998	0	1	0	0	0	1	384	1	0	0	384	0
0	1	0	-4939	-1996	0	0	0	0	0	59	0	1	0	0	0	59
0	0	0	-910	-3599	0	0	0	0	0	248	7	1	0	0	7	241
0	1	0	-4505	-1562	0	0	0	0	0	1	0	1	0	0	0	1
0	1	0	-4908	-4269	0	0	0	0	0	27	0	1	0	0	0	27
0	1	0	-4857	2183	0	0	0	0	0	14	1	1	2183	13	14	0
0	1	0	18018	-4999	1	0	0	0	0	232	103	1	18018	129	232	0
0	1	0	-1645	3859	0	0	0	0	0	2074	25	1	3859	2049	2074	0
0	1	0	-3076	16763	1	0	0	0	0	10882	1	1	0	0	1	10881
0	1	0	2651	-5000	0	0	0	0	0	100578	33	1	2651	2651	2684	97894
0	1	0	-4534	-4151	0	0	0	1	0	208	3	1	0	0	3	205
0	1	0	-4997	-4989	0	1	0	0	0	9642	809	1	0	0	809	8833
0	1	0	-4994	-4971	0	0	0	0	0	12	91	1	0	0	91	0
0	1	0	-2492	-5000	0	0	0	0	0	3	10	1	0	0	10	0
0	1	0	-4818	-4947	0	0	0	1	0	1	0	1	0	0	0	1
0	1	0	-4917	49738	0	0	0	0	0	17	16	1	49738	1	17	0
0	0	0	-5000	-4987	0	0	1	0	0	12	395	1	0	0	395	0
0	1	0	-2665	6934	0	0	0	0	0	1053	12	1	6934	1041	1053	0
0	1	0	-4997	-4974	0	0	0	0	0	58073	89	1	0	0	89	57984
0	1	0	-4995	-4996	0	0	0	0	0	3	387	1	0	0	387	0
0	1	0	-4752	-3601	0	0	0	0	0	247	0	1	0	0	0	247
0	1	0	11366	-4999	0	0	0	0	0	0	108	1	11366	0	108	0
0	1	0	-2756	10939	0	0	0	0	0	962	2	1	10939	960	962	0
0	1	1	-4997	-4978	1	0	0	0	0	117	1908	1	0	0	1908	0
0	1	0	5177	-5000	0	0	0	0	0	703	62	1	5177	641	703	0
0	1	0	-5000	-4994	1	1	0	1	0	13	13	1	0	0	13	0
0	1	0	-4979	-4819	0	0	0	0	0	52	8627	1	0	0	8627	0
0	1	0	-4972	-4717	0	0	0	0	0	154	6169	1	0	0	6169	0
0	1	1	-5000	-4989	0	0	0	0	0	6346	585	1	0	0	585	5761
0	1	0	-4851	-1908	0	0	0	0	0	3	1	1	0	0	1	2
0	1	1	-4949	-4310	0	1	0	0	0	49	0	1	0	0	0	49
0	1	0	-4992	-4961	0	0	1	0	0	6	10277	1	0	0	10277	0
1	-700	5000	1	9000	100	0	0	700	5000	0	100	100
1	-700	-200	1	9000	100	50	0	900	0	0	0	50
1	0	0	1	5000	0	0	0	0	0	0	0	0
1	-500	1000	0	2000	250	0	0	500	0	1	250	250
1	3000	2000	1	-100	500	0	0	0	5000	0	500	500
1	1390	-9875	1	-1988	3324	0	0	9875	1390	0	3324	3324
1	-9689	-9998	1	2661	4	0	0	19687	0	0	4	4
1	-9874	-10000	1	-1999	0	0	250	19874	0	0	0	0
1	-9991	-7352	1	-2000	22	213	85	17343	0	0	0	213
1	-9760	-10000	1	-2000	0	237	0	19760	0	0	0	237
1	-9978	-7547	1	-1980	0	0	0	17525	0	0	0	0
1	-10000	-9213	0	-1854	0	0	0	10000	0	1	0	0
1	-9995	-9804	1	-1997	0	0	0	19799	0	0	0	0
1	-9986	-8307	1	-1988	0	0	0	18293	0	0	0	0
1	-9985	-7666	1	-1998	5	0	0	17651	0	0	5	5
1	-8634	-9994	1	-1915	0	0	0	18628	0	0	0	0
1	-9995	-9644	1	-1965	0	0	0	19639	0	0	0	0
1	-9974	-9814	0	-1991	56	3	6	9974	0	1	0	3
1	-6937	-9978	1	-219	0	500	0	16915	0	0	0	500
1	-10000	-9847	0	-439	0	0	0	10000	0	1	0	0
1	-9987	-6164	1	-853	122	0	0	16151	0	0	122	122
1	-9942	-5334	1	-1943	0	0	0	15276	0	0	0	0
1	-6543	-10000	0	-1873	14	5	5	6543	0	1	0	5
1	-9885	-10000	1	4002	0	0	1007	19885	0	0	0	0
1	-10000	-9856	1	-448	0	0	0	19856	0	0	0	0
1	-9998	-3135	1	-1920	0	14	0	13133	0	0	0	14
1	-8239	-10000	1	-1521	1886	0	0	18239	0	0	1886	1886
1	4390	-9947	1	-1692	0	0	0	9947	4390	0	0	0
1	-10000	-9643	0	-1260	0	0	0	10000	0	1	0	0
1	-3868	-9981	1	-1246	114	0	0	13849	0	0	114	114
1	-10000	-9878	0	-1494	0	24	0	10000	0	1	0	24
1	-9947	4324	1	1444	51	0	0	9947	4324	0	51	51
1	3183	-9938	1	-1939	13	0	0	9938	3183	0	13	13
1	-9998	-9915	1	516	1	0	0	19913	0	0	1	1
1	-9980	-1693	1	-2000	113	0	0	11673	0	0	113	113
1	-9998	-9483	1	-1868	0	0	0	19481	0	0	0	0
1	-9968	4112	0	-1997	30	925	0	9968	0	1	0	925
1	-9957	11738	1	-1895	104	0	0	9957	11738	0	104	104
1	-9953	-4962	1	-1999	44	44	0	14915	0	0	0	44
1	-9876	-10000	1	6186	0	0	0	19876	0	0	0	0
1	-9986	6333	1	-2000	0	0	458	9986	6333	0	0	0
1	-9897	7382	1	-1963	3812	0	0	9897	7382	0	3812	3812
1	-9920	-10000	1	-1986	6	0	12	19920	0	0	0	0
1	-9989	-7653	1	-2000	0	0	3	17642	0	0	0	0
1	-9540	-9997	1	-1798	73	0	328	19537	0	0	0	0
1	-9970	-3539	1	-1971	0	0	0	13509	0	0	0	0
1	-9941	-9999	1	-1942	0	0	0	19940	0	0	0	0
1	-9960	5143	1	-1834	0	0	0	9960	5143	0	0	0
1	-10000	-9459	1	-2000	2331	0	0	19459	0	0	2331	2331
1	-9995	-4844	1	-1997	0	0	0	14839	0	0	0	0
1	-9211	-9996	1	-1981	0	0	0	19207	0	0	0	0
1	-10000	-9803	1	-1932	0	3	0	19803	0	0	0	3
1	-10000	-9737	1	-1994	0	0	0	19737	0	0	0	0
1	-9985	-10000	1	-835	0	0	0	19985	0	0	0	0
1	4913	-9936	0	-657	6	0	0	0	4913	1	6	6
1	-9991	-6008	1	-1993	22	0	0	15999	0	0	22	22
1	-9994	-9730	1	7869	0	0	0	19724	0	0	0	0
1	-9440	-9993	0	-1697	2	0	0	9440	0	1	2	2
1	16467	-9902	1	-1903	2017	0	735	9902	16467	0	0	0
1	-2587	-9980	1	-1980	0	2	0	12567	0	0	0	2
1	-9999	-9628	1	-1980	115	0	0	19627	0	0	115	115
1	-9619	-10000	1	-1989	250	0	0	19619	0	0	250	250
1	-9905	-10000	1	-1906	1	0	0	19905	0	0	1	1
1	-10000	-9634	1	-1999	0	108	0	19634	0	0	0	108
1	-9936	8879	1	-1969	62	573	0	9936	8879	0	0	573`
