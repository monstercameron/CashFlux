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
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func budgetVectorCurrency(t *testing.T, code int64) string {
	t.Helper()
	switch code {
	case 0:
		return "USD"
	case 1:
		return "JPY"
	case 2:
		return "KWD"
	default:
		t.Fatalf("unknown currency code %d", code)
		return ""
	}
}

func setBaseCurrency(t *testing.T, f *kerneltest.Fixture, base string) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{
		Name: "test.base", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: base})
		},
	}); err != nil {
		t.Fatal(err)
	}
}

// TestBudgetsClosingAndLeftoverMatchProvedModel compares budgets.API.Leftover,
// MoveLeftover (+ Undo), Closing (across all periods ending in the month and
// deducting transfer-paid bills), and CopyRaises (+ Undo) against
// formal/lean/CashFlux/BudgetsClosing.lean via formal/lean/vectors/budgets-closing.tsv.
func TestBudgetsClosingAndLeftoverMatchProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budgets-closing.tsv")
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
	baseCur := budgetVectorCurrency(t, v[19])
	amt := func(n int64) money.Money { return money.New(n, baseCur) }
	spendBase := func(id, cat string, d time.Time, n int64) domain.Transaction {
		return domain.Transaction{ID: id, Date: d, CategoryID: cat, AccountID: "checking", Amount: amt(-n)}
	}

	f := kerneltest.New(t)
	setBaseCurrency(t, f, baseCur)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c1-bill", Name: "C1 Bill", ParentID: "c1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
		domain.Category{ID: "c0", Name: "C0", Kind: domain.KindExpense},
	)
	savAcc := domain.Account{
		ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset,
		Currency: baseCur, OwnerID: budgets.Shared, OpeningBalance: amt(bal),
	}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: baseCur, OwnerID: budgets.Shared},
		domain.Account{ID: "loan", Name: "Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: baseCur, OwnerID: budgets.Shared},
		savAcc,
	)
	const baseLim int64 = 100000
	b1 := domain.Budget{ID: "b1", Name: "b1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amt(baseLim)}
	b2 := domain.Budget{ID: "b2", Name: "b2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amt(baseLim), TrackingOnly: b2Trk}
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
	txns := []domain.Transaction{spendBase("t0", "c0", date(time.February, 1), 1)}
	if sp1 > 0 {
		txns = append(txns, spendBase("s1", "c1", date(time.February, 10), sp1))
	}
	if pbt1 > 0 {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "rec-b1", Label: "Car payment", Amount: amt(-pbt1), Cadence: domain.CadenceMonthly,
			NextDue: date(time.March, 15), AccountID: "checking", CategoryID: "c1-bill", Autopost: true,
		})
		txns = append(txns,
			domain.Transaction{ID: "tx-pbt-out", AccountID: "checking", TransferAccountID: "loan", Date: date(time.February, 15), Desc: "Car payment", Amount: amt(-pbt1), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-pbt-in", AccountID: "loan", TransferAccountID: "checking", Date: date(time.February, 15), Desc: "Car payment", Amount: amt(pbt1), Source: domain.TxnSourceRecurring},
		)
	}
	if !b2Miss && sp2 > 0 {
		txns = append(txns, spendBase("s2", "c2", date(time.February, 10), sp2))
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)

	trip := domain.Goal{ID: "trip", Name: "Trip", AccountID: "savings", TargetAmount: amt(1000000)}
	if ear > 0 {
		trip.Allocations = []domain.GoalAllocation{{AccountID: "savings", Amount: amt(ear)}}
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
			t.Fatalf("row %d (%s): err = %v, want %s", row, baseCur, err, budgets.ProblemLeftoverRate)
		}
		return
	}
	if err != nil {
		t.Fatalf("row %d (%s): unexpected Leftover err: %v", row, baseCur, err)
	}
	if got.Found != amt(wantFound) || got.Amount != amt(wantAmt) {
		t.Fatalf("row %d (%s): Found=%v Amount=%v, want %d %d", row, baseCur, got.Found, got.Amount, wantFound, wantAmt)
	}
	var sumBudgets int64
	for _, b := range got.Budgets {
		if b.Amount.Amount < 0 {
			t.Fatalf("row %d (%s): budget %s negative leftover %d", row, baseCur, b.ID, b.Amount.Amount)
		}
		sumBudgets += b.Amount.Amount
	}
	if sumBudgets < got.Found.Amount { // Found is less when another budget was over.
		t.Fatalf("row %d (%s): budget leftovers sum=%d < Found=%d", row, baseCur, sumBudgets, got.Found.Amount)
	}
	if got.Due && got.Amount.IsPositive() {
		beforeDump := setAside(t, f)
		rec, err := api.MoveLeftover(t.Context(), budgets.MoveLeftover{Month: got.Month, Amount: got.Amount})
		if err != nil {
			t.Fatalf("row %d (%s): MoveLeftover: %v", row, baseCur, err)
		}
		if after := setAside(t, f); after != wantEarAfter {
			t.Fatalf("row %d (%s): earmarked after move = %d, want %d", row, baseCur, after, wantEarAfter)
		}
		allGoals := kerneltest.All(t, f, kernel.Goals)
		roomAfter, err := goals.EarmarkRoom(savAcc, amt(bal), allGoals, currency.Rates{Base: baseCur})
		if err != nil || roomAfter != amt(wantRoomAfter) {
			t.Fatalf("row %d (%s): room after move = %v (%v), want %v", row, baseCur, roomAfter, err, amt(wantRoomAfter))
		}
		if _, err := f.Undo(t.Context(), rec); err != nil {
			t.Fatalf("row %d (%s): Undo MoveLeftover: %v", row, baseCur, err)
		}
		if restored := setAside(t, f); restored != beforeDump {
			t.Fatalf("row %d (%s): earmarked after undo = %d, want %d", row, baseCur, restored, beforeDump)
		}
		afterUndo, err := api.Leftover(t.Context(), "")
		if err != nil || !afterUndo.Due || afterUndo.Amount != got.Amount || afterUndo.Found != got.Found {
			t.Fatalf("row %d (%s): Leftover after undo = %+v (%v), want %+v", row, baseCur, afterUndo, err, got)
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
	baseCur := budgetVectorCurrency(t, v[17])
	amt := func(n int64) money.Money { return money.New(n, baseCur) }
	spendBase := func(id, cat string, d time.Time, n int64) domain.Transaction {
		return domain.Transaction{ID: id, Date: d, CategoryID: cat, AccountID: "checking", Amount: amt(-n)}
	}

	f := kerneltest.New(t)
	setBaseCurrency(t, f, baseCur)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
		domain.Category{ID: "c1-bill", Name: "C1 Bill", ParentID: "c1", Kind: domain.KindExpense},
		domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
		domain.Category{ID: "c3", Name: "C3", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: baseCur, OwnerID: budgets.Shared},
		domain.Account{ID: "loan", Name: "Loan", Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: baseCur, OwnerID: budgets.Shared},
	)
	const monthlyLim int64 = 50000
	const weeklyLim int64 = 10000
	b1 := domain.Budget{
		ID: "b1", Name: "b1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared,
		Period: domain.PeriodMonthly, Limit: amt(monthlyLim),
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
	b2Cur := baseCur
	if !b2Valid {
		b2Cur = "PLN"
	}
	b2 := domain.Budget{ID: "b2", Name: "b2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodWeekly, Limit: money.New(weeklyLim, b2Cur)}
	b3 := domain.Budget{ID: "b3", Name: "b3", CategoryID: "c3", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Direction: domain.DirectionSave, Limit: amt(monthlyLim)}
	kerneltest.Seed(t, f, kernel.Budgets, b1, b2, b3)

	var txns []domain.Transaction
	if b1Sp > 0 {
		txns = append(txns, spendBase("s1", "c1", date(time.February, 10), b1Sp))
	}
	if b1Pbt > 0 {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
			ID: "rec-b1", Label: "Car payment", Amount: amt(-b1Pbt), Cadence: domain.CadenceMonthly,
			NextDue: date(time.March, 15), AccountID: "checking", CategoryID: "c1-bill", Autopost: true,
		})
		txns = append(txns,
			domain.Transaction{ID: "tx-pbt-out", AccountID: "checking", TransferAccountID: "loan", Date: date(time.February, 15), Desc: "Car payment", Amount: amt(-b1Pbt), Source: domain.TxnSourceRecurring},
			domain.Transaction{ID: "tx-pbt-in", AccountID: "loan", TransferAccountID: "checking", Date: date(time.February, 15), Desc: "Car payment", Amount: amt(b1Pbt), Source: domain.TxnSourceRecurring},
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
				txns = append(txns, spendBase(ws.id, "c2", date(time.February, ws.day), ws.amt))
			}
		}
	}
	if b3Sp > 0 {
		txns = append(txns, spendBase("s3", "c3", date(time.February, 10), b3Sp))
	}
	if len(txns) > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, txns...)
	}

	got, err := api.Closing(t.Context(), date(time.February, 15), "")
	if err != nil {
		t.Fatalf("row %d (%s): Closing: %v", row, baseCur, err)
	}
	if got.OverTotal.Amount != amt(wantOver) || got.Left.Amount != amt(wantLeft) {
		t.Fatalf("row %d (%s): Closing Over=%v Left=%v, want %v %v", row, baseCur, got.OverTotal.Amount, got.Left.Amount, amt(wantOver), amt(wantLeft))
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
// currency and period conserve deltas across USD, JPY, and KWD, while any
// mismatch withholds totals.
func TestAdjustPreviewAddUpMatchesModel(t *testing.T) {
	for _, baseCur := range []string{"USD", "JPY", "KWD"} {
		t.Run(baseCur, func(t *testing.T) {
			amt := func(n int64) money.Money { return money.New(n, baseCur) }
			f := kerneltest.New(t)
			setBaseCurrency(t, f, baseCur)
			api := budgets.New(f.Kernel)
			kerneltest.Seed(t, f, kernel.Categories,
				domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
				domain.Category{ID: "c2", Name: "C2", Kind: domain.KindExpense},
			)
			kerneltest.Seed(t, f, kernel.Budgets,
				domain.Budget{ID: "b1", Name: "B1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amt(40000)},
				domain.Budget{ID: "b2", Name: "B2", CategoryID: "c2", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amt(60000)},
			)
			same, err := api.AdjustPreview(t.Context(), budgets.Adjustment{Hundredths: 1000})
			if err != nil {
				t.Fatalf("AdjustPreview matching (%s): %v", baseCur, err)
			}
			if same.Before == nil || same.After == nil {
				t.Fatalf("matching preview totals nil (%s): %+v", baseCur, same)
			}
			if same.Before.Currency != baseCur || same.After.Currency != baseCur {
				t.Fatalf("preview currency mismatch: Before=%s After=%s, want %s", same.Before.Currency, same.After.Currency, baseCur)
			}
			var sumBefore, sumAfter, sumDelta int64
			for _, ch := range same.Changes {
				sumBefore += ch.Before.Amount
				sumAfter += ch.After.Amount
				sumDelta += ch.After.Amount - ch.Before.Amount
			}
			if same.Before.Amount != sumBefore || same.After.Amount != sumAfter || same.After.Amount-same.Before.Amount != sumDelta {
				t.Fatalf("preview totals broke conservation (%s): Before=%d After=%d sumBefore=%d sumAfter=%d sumDelta=%d",
					baseCur, same.Before.Amount, same.After.Amount, sumBefore, sumAfter, sumDelta)
			}

			f2 := kerneltest.New(t)
			setBaseCurrency(t, f2, baseCur)
			api2 := budgets.New(f2.Kernel)
			kerneltest.Seed(t, f2, kernel.Categories,
				domain.Category{ID: "c1", Name: "C1", Kind: domain.KindExpense},
				domain.Category{ID: "c3", Name: "C3", Kind: domain.KindExpense},
			)
			kerneltest.Seed(t, f2, kernel.Budgets,
				domain.Budget{ID: "b1", Name: "B1", CategoryID: "c1", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: amt(40000)},
				domain.Budget{ID: "b3", Name: "B3", CategoryID: "c3", OwnerID: budgets.Shared, Scope: domain.ScopeShared, Period: domain.PeriodWeekly, Limit: amt(20000)},
			)
			mixed, err := api2.AdjustPreview(t.Context(), budgets.Adjustment{Hundredths: 1000})
			if err != nil {
				t.Fatalf("AdjustPreview mixed period (%s): %v", baseCur, err)
			}
			if mixed.Before != nil || mixed.After != nil {
				t.Fatalf("mixed-period preview (%s) must withhold totals, got Before=%v After=%v", baseCur, mixed.Before, mixed.After)
			}
		})
	}
}
