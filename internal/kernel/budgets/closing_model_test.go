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
// MoveLeftover (+ Undo), Closing (across all periods ending in the month and
// deducting transfer-paid bills), and CopyRaises (+ Undo) against
// formal/lean/CashFlux/BudgetsClosing.lean via formal/lean/vectors/budgets-closing.tsv.
func TestBudgetsClosingAndLeftoverMatchProvedModel(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(budgetsClosingVectors), "\n")
	if len(lines) < 140 {
		t.Fatalf("budgets-closing.tsv has only %d lines, want >= 140", len(lines))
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
	sp1, pbt1, sp2 := v[3], v[4], v[5]
	b2Sav, b2Roll, b2Wk, b2Env, b2Miss, b2Trk := v[6] == 1, v[7] == 1, v[8] == 1, v[9] == 1, v[10] == 1, v[11] == 1
	bal, ear := v[12], v[13]
	wantOK, wantFound, wantAmt, wantEarAfter, wantRoomAfter := v[14] == 1, v[15], v[16], v[17], v[18]

	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c1-bill", Name: "C1 Bill", ParentID: "c1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
		domain.Category{ID: "c0", Name: "C0", Kind: domain.KindExpense},
	)
	savAcc := domain.Account{
		ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset,
		Currency: "USD", OwnerID: budgets.Shared, OpeningBalance: usd(bal),
	}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "loan", Name: "Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", OwnerID: budgets.Shared},
		savAcc,
	)
	const baseLim int64 = 100000
	b1 := domain.Budget{ID: "b1", Name: "b1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(baseLim)}
	b2 := domain.Budget{ID: "b2", Name: "b2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(baseLim), TrackingOnly: b2Trk}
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

	// Seed a Feb 1 transaction so February is recorded as a whole month, plus spending and optional transfer-paid bill.
	txns := []domain.Transaction{spend("t0", "c0", date(time.February, 1), 1)}
	if sp1 > 0 {
		txns = append(txns, spend("s1", "c1", date(time.February, 10), sp1))
	}
	if pbt1 > 0 {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "rec-b1", Label: "Car payment", Amount: usd(-pbt1), Cadence: domain.CadenceMonthly,
			NextDue: date(time.March, 15), AccountID: "checking", CategoryID: "c1-bill", Autopost: true,
		})
		txns = append(txns,
			domain.Transaction{ID: "tx-pbt-out", AccountID: "checking", TransferAccountID: "loan", Date: date(time.February, 15), Desc: "Car payment", Amount: usd(-pbt1), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-pbt-in", AccountID: "loan", TransferAccountID: "checking", Date: date(time.February, 15), Desc: "Car payment", Amount: usd(pbt1), Source: domain.TxnSourceRecurring},
		)
	}
	if !b2Miss && sp2 > 0 {
		txns = append(txns, spend("s2", "c2", date(time.February, 10), sp2))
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
	b1Sp, b1Pbt := v[1], v[2]
	w1Sp, w2Sp, w3Sp, w4Sp, b2Valid := v[3], v[4], v[5], v[6], v[7] == 1
	b3Sp := v[8]
	lastTop, nextBoost, nextTop := v[9], v[10], v[11]
	wantOver, wantLeft, wantMiss, wantCopied, wantNextBoost := v[12], v[13], v[14] == 1, v[15], v[16]

	f := kerneltest.New(t)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c1-bill", Name: "C1 Bill", ParentID: "c1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
		domain.Category{ID: "c3", Name: "C3", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "loan", Name: "Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: "USD", OwnerID: budgets.Shared},
	)
	const monthlyLim int64 = 50000
	const weeklyLim int64 = 10000
	b1 := domain.Budget{
		ID: "b1", Name: "b1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: usd(monthlyLim),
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
	b2 := domain.Budget{ID: "b2", Name: "b2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodWeekly, Limit: money.New(weeklyLim, b2Cur)}
	b3 := domain.Budget{ID: "b3", Name: "b3", CategoryID: "c3", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: usd(monthlyLim)}
	kerneltest.Seed(t, f, kernel.Budgets, b1, b2, b3)

	var txns []domain.Transaction
	if b1Sp > 0 {
		txns = append(txns, spend("s1", "c1", date(time.February, 10), b1Sp))
	}
	if b1Pbt > 0 {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "rec-b1", Label: "Car payment", Amount: usd(-b1Pbt), Cadence: domain.CadenceMonthly,
			NextDue: date(time.March, 15), AccountID: "checking", CategoryID: "c1-bill", Autopost: true,
		})
		txns = append(txns,
			domain.Transaction{ID: "tx-pbt-out", AccountID: "checking", TransferAccountID: "loan", Date: date(time.February, 15), Desc: "Car payment", Amount: usd(-b1Pbt), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-pbt-in", AccountID: "loan", TransferAccountID: "checking", Date: date(time.February, 15), Desc: "Car payment", Amount: usd(b1Pbt), Source: domain.TxnSourceRecurring},
		)
	}
	if b2Valid {
		weekSpends := []struct {
			id  string
			day int
			amt int64
		}{
			{"w1", 3, w1Sp},
			{"w2", 10, w2Sp},
			{"w3", 17, w3Sp},
			{"w4", 27, w4Sp},
		}
		for _, ws := range weekSpends {
			if ws.amt > 0 {
				txns = append(txns, spend(ws.id, "c2", date(time.February, ws.day), ws.amt))
			}
		}
	}
	if b3Sp > 0 {
		txns = append(txns, spend("s3", "c3", date(time.February, 10), b3Sp))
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

// budgetsClosingVectors is a verbatim copy of formal/lean/vectors/budgets-closing.tsv (143 rows).
const budgetsClosingVectors = `0	1	0	60000	0	90000	0	0	0	0	0	0	100000	0	1	50000	50000	50000	50000
0	1	0	0	100000	100000	0	0	0	0	0	0	100000	0	1	0	0	0	100000
0	1	0	20000	50000	90000	0	0	0	0	0	0	100000	0	1	40000	40000	40000	60000
0	1	0	60000	50000	90000	0	0	0	0	0	0	100000	0	1	10000	10000	10000	90000
0	1	0	60000	0	90000	0	0	0	0	0	0	12000	0	1	50000	12000	12000	0
0	1	0	60000	0	90000	0	0	0	0	0	0	100000	90000	1	50000	10000	100000	0
0	1	0	60000	0	90000	0	0	0	0	0	0	50000	50000	1	50000	0	50000	0
0	1	0	60000	0	105000	0	0	0	0	0	0	100000	0	1	40000	40000	40000	60000
0	1	0	103000	0	102000	0	0	0	0	0	0	100000	0	1	0	0	0	100000
0	1	0	60000	0	90000	1	0	0	0	0	0	100000	0	1	40000	40000	40000	60000
0	1	0	60000	0	90000	0	1	0	0	0	0	100000	0	1	40000	40000	40000	60000
0	1	0	60000	0	90000	0	0	1	0	0	0	100000	0	1	40000	40000	40000	60000
0	1	0	60000	0	90000	0	0	0	1	0	0	100000	0	1	40000	40000	40000	60000
0	1	0	60000	0	90000	0	0	0	0	0	1	100000	0	1	40000	40000	40000	60000
0	1	0	60000	0	90000	0	0	0	0	1	0	100000	0	0	0	0	0	100000
0	0	0	60000	0	90000	0	0	0	0	0	0	100000	0	1	0	0	0	100000
0	1	1	60000	0	90000	0	0	0	0	0	0	100000	0	1	0	0	0	100000
0	1	0	0	0	12879	0	0	1	0	0	0	18382	3406	1	100000	14976	18382	0
0	1	0	0	0	38797	0	0	1	0	0	0	1292	49803	1	100000	0	49803	0
0	1	0	64	0	0	0	0	0	0	0	0	27583	318	1	199936	27265	27583	0
0	1	0	6657	0	1920	0	0	0	1	0	0	31	2686	1	93343	0	2686	0
0	0	0	11894	0	1013	0	0	0	0	0	0	372	3	1	0	0	3	369
0	1	0	0	0	4615	1	0	0	1	1	0	1926	5	1	100000	1921	1926	0
0	1	0	7255	0	470	0	0	0	0	1	0	341	20	0	0	0	20	321
0	1	0	4903	0	166	0	0	0	0	0	0	37	0	1	194931	37	37	0
0	0	0	6	0	1	1	0	0	0	0	0	15660	3	1	0	0	3	15657
0	1	0	4599	499	118	0	0	0	0	1	0	53	0	0	0	0	0	53
0	1	0	4041	0	72	0	0	0	0	0	0	8	71	1	195887	0	71	0
0	1	0	4	193	1859	0	0	0	0	0	0	7362	1	1	197944	7361	7362	0
0	1	0	4	0	18971	1	0	0	0	0	1	8090	25	1	99996	8065	8090	0
0	1	0	0	0	3246	1	0	0	0	0	0	557	13	1	100000	544	557	0
0	1	0	92	25	219	0	0	0	0	0	0	2	89	1	199664	0	89	0
0	1	0	12	0	9292	0	0	0	0	0	0	47563	74	1	190696	47489	47563	0
0	1	0	1188	0	3	0	0	1	0	0	0	3	1314	1	98812	0	1314	0
0	1	0	1605	0	68	0	0	0	0	0	0	3	1730	1	198327	0	1730	0
0	1	0	19	0	70930	0	0	0	0	0	0	43665	17	1	129051	43648	43665	0
0	1	1	628	1	19	0	0	1	0	0	0	2	10994	1	0	0	10994	0
0	1	0	1899	0	234	1	0	0	0	0	0	9	1000	1	98101	0	1000	0
0	1	0	3	0	1	1	1	0	0	1	0	15754	1	1	99997	15753	15754	0
0	1	0	2	0	0	0	0	0	0	0	0	2609	0	1	199998	2609	2609	0
0	1	0	7	0	2	0	0	0	0	1	0	0	24749	0	0	0	24749	0
0	0	0	4	0	25043	1	0	0	0	0	0	14162	17	1	0	0	17	14145
0	1	0	3223	20	535	0	0	0	0	0	0	22	277	1	196222	0	277	0
0	0	0	62	0	61	0	0	1	0	1	0	12	38331	1	0	0	38331	0
0	1	0	1	174	12336	1	1	0	0	0	1	1456	47	1	99825	1409	1456	0
0	0	0	259	0	2	0	1	0	0	0	1	1	384	1	0	0	384	0
0	1	0	1597	0	188	0	0	0	0	0	0	59	0	1	198215	59	59	0
0	0	0	4090	1526	377	0	0	0	0	0	1	248	7	1	0	0	7	241
0	1	0	15	0	6	0	0	0	0	0	0	1	0	1	199979	1	1	0
0	1	0	92	0	27	0	0	0	0	0	0	27	0	1	199881	27	27	0
0	1	0	143	1164	15	0	0	0	0	0	0	14	1	1	198678	13	14	0
0	1	0	6634	6	3945	1	0	0	0	0	0	232	103	1	93360	129	232	0
0	1	0	3	0	8859	0	0	0	0	0	0	2074	25	1	191138	2049	2074	0
0	1	0	4	1	3	1	0	0	0	0	1	10882	1	1	99995	10881	10882	0
0	1	0	99	0	2	0	0	0	0	0	0	100578	33	1	199899	100545	100578	0
0	1	0	52690	79	849	0	0	0	1	0	0	208	3	1	47231	205	208	0
0	1	0	113323	40	20523	0	1	0	0	0	1	9642	809	1	0	0	809	8833
0	1	0	2014	0	29	0	0	0	0	0	0	12	91	1	197957	0	91	0
0	1	0	460	0	75	0	0	0	0	0	0	3	10	1	199465	0	10	0
0	1	0	22	0	5	0	0	0	1	0	0	1	0	1	99978	1	1	0
0	1	0	83	1	210	0	0	0	0	0	0	17	16	1	199706	1	17	0
0	0	0	25870	0	6797	0	0	1	0	0	0	12	395	1	0	0	395	0
0	1	0	3	0	11934	0	0	0	0	0	0	1053	12	1	188063	1041	1053	0
0	1	0	3	0	0	0	0	0	0	0	0	58073	89	1	199997	57984	58073	0
0	1	0	261	0	644	0	0	0	0	0	0	3	387	1	199095	0	387	0
0	1	0	12280	0	375	0	0	0	0	0	0	247	0	1	187345	247	247	0
0	1	0	238	107	45	0	0	0	0	0	1	0	108	1	99655	0	108	0
0	1	0	0	193	3651	0	0	0	0	0	0	962	2	1	196156	960	962	0
0	1	1	9975	243	7286	1	0	0	0	0	0	117	1908	1	0	0	1908	0
0	1	0	1985	0	1344	0	0	0	0	0	0	703	62	1	196671	641	703	0
0	1	0	2959	0	270	1	1	0	1	0	0	13	13	1	97041	0	13	0
0	1	0	8501	0	1717	0	0	0	0	0	0	52	8627	1	189782	0	8627	0
0	1	0	55196	11672	11547	0	0	0	0	0	1	154	6169	1	33132	0	6169	0
0	1	1	69068	9	9035	0	0	0	0	0	0	6346	585	1	0	0	585	5761
0	1	0	21	0	4	0	0	0	0	0	0	3	1	1	199975	2	3	0
0	1	1	31027	0	178	0	1	0	0	0	0	49	0	1	0	0	0	49
0	1	0	1960	0	39	0	0	1	0	0	0	6	10277	1	98040	0	10277	0
1	0	0	0	30000	0	0	1	50000	0	0	0	20000	80000	0	0	0
1	0	0	0	0	0	30000	1	50000	0	0	0	20000	80000	0	0	0
1	50000	0	15000	30000	0	0	1	50000	100	0	0	25000	20100	0	100	100
1	10000	40000	10000	10000	10000	10000	1	0	0	0	0	0	0	0	0	0
1	20000	40000	10000	10000	10000	10000	1	0	100	50	0	9900	0	0	0	50
1	50500	0	0	0	0	0	0	20000	250	0	0	250	0	1	250	250
1	62	0	125	248	119	23	1	1916	3324	0	0	0	92747	0	3324	3324
1	1	18	0	1	0	10415	1	53	4	0	0	415	79984	0	4	4
1	4990	0	2	25	8	3	1	1	0	0	250	0	84972	0	0	0
1	25	0	0	3	2	0	1	4055	22	213	85	0	89992	0	0	213
1	3568	0	3	10	2	1	1	1	0	237	0	0	86416	0	0	237
1	0	0	405	2704	15	398	1	20	0	0	0	0	86478	0	0	0
1	20	0	787	13326	2445	1804	0	2194	0	0	0	0	49980	1	0	0
1	4933	0	4	447	62	29	1	3	0	0	0	0	84525	0	0	0
1	61726	537	29	920	23	22	1	12	0	0	0	12263	39006	0	0	0
1	7	154	14	25	25	0	1	670	5	0	0	0	89780	0	5	5
1	25942	0	214	977	336	79	1	5	0	0	0	0	62452	0	0	0
1	7141	0	100	607	478	93	1	3	0	0	0	0	81581	0	0	0
1	2	53	26	181	52	3	0	569	56	3	6	0	50001	1	0	3
1	1015	0	374	1	6128	3439	1	0	0	500	0	0	79043	0	0	500
1	2	0	4249	0	0	3219	0	25	0	0	0	0	49998	1	0	0
1	381	0	3836	1	9590	2805	1	58491	122	0	0	0	73509	0	122	122
1	2	0	58	821	180	51	1	441	0	0	0	0	88888	0	0	0
1	385	4	4864	1	10618	3833	0	26751	14	5	5	0	49625	1	0	5
1	11379	0	0	6	1	0	1	2	0	0	1007	0	78614	0	0	0
1	0	4	4240	0	9995	3210	1	16	0	0	0	0	72551	0	0	0
1	338	0	6865	0	0	1738	1	28752	0	14	0	0	81059	0	0	14
1	1761	0	3168	0	4826	90	1	3	1886	0	0	0	82041	0	1886	1886
1	0	0	1461	3760	1071	430	1	52	0	0	0	0	83278	0	0	0
1	22502	1	1	0	3	6495	0	4	0	0	0	0	27497	1	0	0
1	6132	1	1395	3694	1005	365	1	2	114	0	0	0	77522	0	114	114
1	11	0	634	8054	1269	628	0	1018	0	24	0	0	49989	1	0	24
1	629	0	14324	1	0	1006	1	0	51	0	0	4324	78415	0	51	51
1	7	5242	126	505	377	120	1	125	13	0	0	0	83636	0	13	13
1	22	0	1109	0	0	4174	1	468	1	0	0	0	84696	0	1	1
1	116	0	3	46	13	1	1	5618	113	0	0	0	89934	0	113	113
1	134	0	517	3840	1151	511	1	13188	0	0	0	0	83847	0	0	0
1	160	0	0	27	10	1	0	3231	30	925	0	0	49870	1	0	925
1	0	0	1258	5605	868	227	1	41	104	0	0	0	82146	0	104	104
1	559	298	6	41	8	3	1	43309	44	44	0	0	89129	0	0	44
1	5372	0	1	6	2	0	1	2	0	0	0	0	84619	0	0	0
1	78	0	5	8	7	0	1	5452	0	0	458	0	89902	0	0	0
1	7	0	230	1249	96	31	1	357	3812	0	0	0	92199	0	3812	3812
1	80	0	15	202	73	9	1	3406	6	0	12	0	89627	0	0	0
1	11	38	3	6	5	0	1	682	0	0	3	0	89937	0	0	0
1	12	7	843	0	14789	3908	1	202	73	0	328	4789	75303	0	0	0
1	0	1209	61	569	56	55	1	61	0	0	0	0	88050	0	0	0
1	59	2614	187	1974	309	52	1	5178	0	0	0	0	84805	0	0	0
1	9640	0	2855	0	417	801	1	6	0	0	0	0	76287	0	0	0
1	2206	0	29	24	23	6	1	0	2331	0	0	0	90043	0	2331	2331
1	0	4000	36	1311	158	30	1	3	0	0	0	0	84465	0	0	0
1	789	0	148	4495	1806	142	1	0	0	0	0	0	82620	0	0	0
1	0	0	0	0	3	5822	1	68	0	3	0	0	84175	0	0	3
1	392	6275	7	1538	129	1	1	646	0	0	0	0	81658	0	0	0
1	10639	0	0	1	0	2824	1	13	0	0	0	0	76536	0	0	0
1	6721	0	0	3	0	7097	0	3	6	0	0	0	43285	1	6	6
1	1	276	8	19	18	1	1	279	22	0	0	0	89699	0	22	22
1	6	9	0	9	0	15623	1	141	0	0	0	5623	79976	0	0	0
1	48	0	943	0	6698	937	0	14639	2	0	0	0	49954	1	2	2
1	3	0	226	7645	860	220	1	97	2017	0	735	0	83063	0	0	0
1	1	0	116	879	239	110	1	52	0	2	0	0	88655	0	0	2
1	501	0	116	111	111	46	1	26868	115	0	0	0	89230	0	115	115
1	2429	632	60	247	118	5	1	1	250	0	0	0	86759	0	250	250
1	0	0	6879	2	12633	1752	1	30	1	0	0	2633	71368	0	1	1
1	1007	0	14	105	8	7	1	0	0	108	0	0	88859	0	0	108
1	0	1339	63	186	58	25	1	7999	62	573	0	0	88391	0	0	573`
