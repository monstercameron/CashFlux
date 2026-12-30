// SPDX-License-Identifier: MIT

package accounts_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// 1. Ten statements in a row on one account, worked out by hand.
// Checking opens with $1,000.00 on 2026-01-01. Across 10 consecutive monthly statements (Jan..Oct 2026),
// each month has paycheck +$2,500.00 (day 1), rent -$1,200.00 (day 5), groceries -(300+m*10).00 (day 12),
// transfer to savings -$200.00 (day 18), and an uncleared check on day 25 of -$50.00 that clears on the
// FOLLOWING month's statement (plus month 5 has a -$15.25 statement correction, and month 8 is finished
// with a -$4.50 unexplained difference).
// Every single figure of Reconciliation (Cleared, Difference, Open, Outstanding, Later, Period, History)
// and Details/Balance is checked against hand-computed paper numbers.
func TestTenStatementsInARowWorkedOutByHand(t *testing.T) {
	ctx := t.Context()
	f, api := household(t, ruled)
	f.Clock.Set(time.Date(2026, time.November, 5, 12, 0, 0, 0, time.UTC))

	chk := asset("seq-chk", "Seq Checking", domain.TypeChecking)
	chk.OpeningBalance = usd(1_000_00)
	chk.BalanceAsOf = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	sav := asset("seq-sav", "Seq Savings", domain.TypeSavings)
	sav.OpeningBalance = usd(0)
	kerneltest.Seed(t, f, kernel.Accounts, chk, sav)

	var allTxns []domain.Transaction
	for m := 1; m <= 10; m++ {
		mo := time.Month(m)
		groc := int64(300+m*10) * 100
		pay := domain.Transaction{ID: fmt.Sprintf("m%02d-pay", m), AccountID: "seq-chk", Date: time.Date(2026, mo, 1, 0, 0, 0, 0, time.UTC), Payee: "Employer", Amount: usd(2_500_00)}
		rent := domain.Transaction{ID: fmt.Sprintf("m%02d-rent", m), AccountID: "seq-chk", Date: time.Date(2026, mo, 5, 0, 0, 0, 0, time.UTC), Payee: "Landlord", Amount: usd(-1_200_00)}
		gro := domain.Transaction{ID: fmt.Sprintf("m%02d-gro", m), AccountID: "seq-chk", Date: time.Date(2026, mo, 12, 0, 0, 0, 0, time.UTC), Payee: "Market", Amount: usd(-groc)}
		xferOut := domain.Transaction{ID: fmt.Sprintf("m%02d-xout", m), AccountID: "seq-chk", TransferAccountID: "seq-sav", TransferGroupID: fmt.Sprintf("xg%02d", m), Date: time.Date(2026, mo, 18, 0, 0, 0, 0, time.UTC), Payee: "Savings", Amount: usd(-200_00)}
		xferIn := domain.Transaction{ID: fmt.Sprintf("m%02d-xin", m), AccountID: "seq-sav", TransferAccountID: "seq-chk", TransferGroupID: fmt.Sprintf("xg%02d", m), Date: time.Date(2026, mo, 18, 0, 0, 0, 0, time.UTC), Payee: "Checking", Amount: usd(200_00)}
		lateCheck := domain.Transaction{ID: fmt.Sprintf("m%02d-chk", m), AccountID: "seq-chk", Date: time.Date(2026, mo, 25, 0, 0, 0, 0, time.UTC), Payee: "Check", Amount: usd(-50_00)}
		allTxns = append(allTxns, pay, rent, gro, xferOut, xferIn, lateCheck)
	}
	kerneltest.Seed(t, f, kernel.Transactions, allTxns...)

	// Hand-worked running cleared and ledger balances for months 1..10:
	// Month m activity (booked): +2500 - 1200 - (300+10m) - 200 - 50 = +(750 - 10m) dollars.
	// Cleared on statement m:
	//   m=1: pay, rent, gro, xout clear; m01-chk (-50) stays open -> cleared delta = +800 - 10*1 = +790 -> $1,790.00
	//   m>=2: prev month's check (-50) clears, current month's check (-50) stays open -> cleared delta = +750 - 10*m
	//   m=5: add statement correction -$15.25 -> cleared delta includes -15.25
	//   m=8: statement is -$4.50 below cleared (forced finish, Difference = -$4.50, cleared itself unchanged)
	clearedPaper := int64(1_000_00)
	ledgerPaper := int64(1_000_00)
	for m := 1; m <= 10; m++ {
		mo := time.Month(m)
		endDay := time.Date(2026, mo+1, 0, 0, 0, 0, 0, time.UTC) // last day of month m
		groc := int64(300+m*10) * 100
		monthNet := int64(2_500_00) - 1_200_00 - groc - 200_00 - 50_00
		prevLedger := ledgerPaper
		ledgerPaper += monthNet

		// Determine what clears on statement m.
		tickIDs := []string{
			fmt.Sprintf("m%02d-pay", m),
			fmt.Sprintf("m%02d-rent", m),
			fmt.Sprintf("m%02d-gro", m),
			fmt.Sprintf("m%02d-xout", m),
		}
		clearedDelta := int64(2_500_00) - 1_200_00 - groc - 200_00
		if m > 1 {
			tickIDs = append(tickIDs, fmt.Sprintf("m%02d-chk", m-1))
			clearedDelta -= 50_00
		}
		stmtBal := clearedPaper + clearedDelta
		var wantCorrection int64
		if m == 5 {
			wantCorrection = -15_25
			stmtBal += wantCorrection
		}
		var wantForcedDiff int64
		if m == 8 {
			wantForcedDiff = -4_50
			stmtBal += wantForcedDiff
		}

		// Tick this month's cleared items.
		f.Clock.Set(endDay.Add(18 * time.Hour))
		if _, err := api.SetCleared(ctx, "seq-chk", true, tickIDs...); err != nil {
			t.Fatalf("month %d SetCleared: %v", m, err)
		}
		bal := usd(stmtBal)
		stmt := accounts.Statement{Day: endDay, Balance: &bal}
		rec, err := api.Reconciliation(ctx, "seq-chk", &stmt)
		if err != nil {
			t.Fatalf("month %d Reconciliation: %v", m, err)
		}
		wantCleared := clearedPaper + clearedDelta
		if rec.Cleared != usd(wantCleared) {
			t.Fatalf("month %d Cleared = %v, want %v", m, rec.Cleared, usd(wantCleared))
		}
		if rec.Difference != usd(stmtBal-wantCleared) {
			t.Fatalf("month %d Difference = %v, want %v", m, rec.Difference, usd(stmtBal-wantCleared))
		}
		// Only this month's -$50 check is still open through endDay.
		if len(rec.Open) != 1 || rec.Open[0].ID != fmt.Sprintf("m%02d-chk", m) || rec.Outstanding != usd(-50_00) {
			t.Fatalf("month %d Open = %+v, Outstanding = %v", m, rec.Open, rec.Outstanding)
		}
		if wantLater := (10 - m) * 5; rec.Later != wantLater {
			t.Fatalf("month %d Later = %d, want %d", m, rec.Later, wantLater)
		}
		// Check Period ("How the balance adds up") against paper!
		if rec.Period.Opening != usd(prevLedger) || rec.Period.In != usd(2_500_00) ||
			rec.Period.Out != usd(1_200_00+groc+50_00) || rec.Period.Transfers != usd(-200_00) ||
			rec.Period.Corrections != usd(0) || rec.Period.Closing != usd(ledgerPaper) {
			t.Fatalf("month %d Period = %+v, want opening=%d in=250000 out=%d transfers=-20000 closing=%d",
				m, rec.Period, prevLedger, 1_200_00+groc+50_00, ledgerPaper)
		}

		// Apply month 5 correction or month 8 forced finish.
		if m == 5 {
			if _, err := api.AdjustToStatement(ctx, "seq-chk", accounts.Adjustment{
				EntryID: "m05-adj", Statement: stmt, Difference: rec.Difference, Description: "Bank fee",
			}); err != nil {
				t.Fatalf("month 5 AdjustToStatement: %v", err)
			}
			ledgerPaper += wantCorrection
			clearedDelta += wantCorrection
			rec, err = api.Reconciliation(ctx, "seq-chk", &stmt)
			if err != nil || !rec.Matches || rec.Period.Corrections != usd(wantCorrection) || rec.Period.Closing != usd(ledgerPaper) {
				t.Fatalf("month 5 after adjust: %+v (%v)", rec, err)
			}
		}

		fin := accounts.Finish{Statement: stmt, After: &rec.After}
		if m == 8 {
			d := usd(wantForcedDiff)
			fin.Accepted = &d
		}
		if _, err := api.FinishReconciliation(ctx, "seq-chk", fin); err != nil {
			t.Fatalf("month %d FinishReconciliation: %v", m, err)
		}
		clearedPaper += clearedDelta

		// Check Past statements order & count.
		after, err := api.Reconciliation(ctx, "seq-chk", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(after.History) != m || !after.History[0].Day.Equal(endDay) || after.History[0].Balance != usd(stmtBal) ||
			after.History[0].Forced != (m == 8) || after.History[0].Difference != usd(wantForcedDiff) {
			t.Fatalf("month %d History[0] = %+v (len %d)", m, after.History[0], len(after.History))
		}
	}

	// Verify final account balance on Nov 5 against hand-computed paper total:
	// Opening 1000 + sum_{m=1..10}(750 - 10m) - 15.25 = 1000 + (7500 - 550) - 15.25 = 7,934.75!
	f.Clock.Set(time.Date(2026, time.November, 5, 12, 0, 0, 0, time.UTC))
	finalBal, err := api.Balance(ctx, "seq-chk")
	if err != nil || finalBal.Now != usd(7_934_75) {
		t.Fatalf("final balance after 10 statements = %v (%v), want $7,934.75", finalBal.Now, err)
	}
	// All 10 finished reconciliations must hold!
	acc := record(t, f, kernel.Accounts, "seq-chk")
	rows := kerneltest.All(t, f, kernel.Transactions)
	for i, past := range acc.Reconciliations {
		if !reconcile.Holds(acc, rows, past) {
			t.Errorf("reconciliation %d (%s) does not hold", i+1, past.Through().Format(time.DateOnly))
		}
	}
}

// 2. Statements of a card with its other sign (both NegativeOwed and PositiveOwed, including
// charges, payments, corrections, and crossing zero into a credit balance in the user's favor).
func TestCardStatementsBothSignsAndCreditBalance(t *testing.T) {
	ctx := t.Context()
	for _, sign := range []domain.LiabilitySign{domain.LiabilityNegativeOwed, domain.LiabilityPositiveOwed} {
		t.Run(string(sign), func(t *testing.T) {
			f, api := household(t, ruled)
			f.Clock.Set(time.Date(2026, time.April, 20, 12, 0, 0, 0, time.UTC))
			c := debt("cc-sign", "Sign Card", domain.TypeCreditCard, sign)
			conv := reconcile.ConventionFor(c)
			c.OpeningBalance = usd(reconcile.Stored(-400_00, conv)) // owes $400
			kerneltest.Seed(t, f, kernel.Accounts, c)
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{ID: "c1", AccountID: "cc-sign", Date: time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC), Payee: "Dinner", Amount: usd(reconcile.Stored(-120_00, conv))},
				domain.Transaction{ID: "c2", AccountID: "cc-sign", Date: time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC), Payee: "Payment", Amount: usd(reconcile.Stored(200_00, conv))},
				domain.Transaction{ID: "c3", AccountID: "cc-sign", Date: time.Date(2026, time.April, 2, 0, 0, 0, 0, time.UTC), Payee: "Refund", Amount: usd(reconcile.Stored(370_00, conv))},
			)
			// Statement 1 (Mar 31): owes $320.00 (-400 - 120 + 200 = -320).
			if _, err := api.SetCleared(ctx, "cc-sign", true, "c1", "c2"); err != nil {
				t.Fatal(err)
			}
			mar31 := time.Date(2026, time.March, 31, 0, 0, 0, 0, time.UTC)
			owed320 := usd(320_00)
			st1 := accounts.Statement{Day: mar31, Balance: &owed320, Owed: true}
			rec1, err := api.Reconciliation(ctx, "cc-sign", &st1)
			if err != nil {
				t.Fatal(err)
			}
			if !rec1.Matches || rec1.Cleared != usd(-320_00) || rec1.Later != 1 ||
				rec1.Period.Opening != usd(-400_00) || rec1.Period.In != usd(200_00) ||
				rec1.Period.Out != usd(120_00) || rec1.Period.Closing != usd(-320_00) {
				t.Fatalf("stmt1 = %+v", rec1)
			}
			if _, err := api.FinishReconciliation(ctx, "cc-sign", accounts.Finish{Statement: st1, After: &rec1.After}); err != nil {
				t.Fatal(err)
			}

			// Statement 2 (Apr 15): refund of +$370 puts card +$50.00 in your favor (-320 + 370 = +50)!
			f.Clock.Set(time.Date(2026, time.April, 20, 13, 0, 0, 0, time.UTC))
			if _, err := api.SetCleared(ctx, "cc-sign", true, "c3"); err != nil {
				t.Fatal(err)
			}
			apr15 := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC)
			favor50 := usd(50_00)
			st2 := accounts.Statement{Day: apr15, Balance: &favor50, Owed: false}
			rec2, err := api.Reconciliation(ctx, "cc-sign", &st2)
			if err != nil {
				t.Fatal(err)
			}
			if !rec2.Matches || rec2.Cleared != usd(50_00) || rec2.Period.Opening != usd(-320_00) ||
				rec2.Period.In != usd(370_00) || rec2.Period.Out != usd(0) || rec2.Period.Closing != usd(50_00) {
				t.Fatalf("stmt2 = %+v", rec2)
			}
			if _, err := api.FinishReconciliation(ctx, "cc-sign", accounts.Finish{Statement: st2, After: &rec2.After}); err != nil {
				t.Fatal(err)
			}
			acc := record(t, f, kernel.Accounts, "cc-sign")
			if len(acc.Reconciliations) != 2 || !reconcile.Holds(acc, kerneltest.All(t, f, kernel.Transactions), acc.Reconciliations[0]) ||
				!reconcile.Holds(acc, kerneltest.All(t, f, kernel.Transactions), acc.Reconciliations[1]) {
				t.Fatalf("card reconciliations do not hold: %+v", acc.Reconciliations)
			}
		})
	}
}

// 3. A statement for a day BEFORE the last matched one:
// Checking has Feb 28 already matched at $700 (Opening $1,000, Jan 10 -$100, Feb 10 -$200).
// Now the person enters a statement for Jan 31 ($900):
//   - Period ("How the balance adds up") MUST close at $900 (Opening $1,000, Out $100, Closing $900, First zero),
//     NEVER pulling Feb 10 (-$200) into Jan 31's Opening/Closing!
//   - Recording Jan 31 inserts it before Feb 28 in history, leaves BalanceAsOf at Feb 28, and both matches hold!
func TestStatementBeforeLastMatchedDayHasExactPeriodAndHistoryOrder(t *testing.T) {
	ctx := t.Context()
	f, api := household(t, ruled)
	f.Clock.Set(time.Date(2026, time.March, 5, 12, 0, 0, 0, time.UTC))

	chk := asset("back-chk", "Back Checking", domain.TypeChecking)
	chk.OpeningBalance = usd(1_000_00)
	kerneltest.Seed(t, f, kernel.Accounts, chk)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "jan10", AccountID: "back-chk", Date: time.Date(2026, time.January, 10, 0, 0, 0, 0, time.UTC), Payee: "Rent", Amount: usd(-100_00)},
		domain.Transaction{ID: "feb10", AccountID: "back-chk", Date: time.Date(2026, time.February, 10, 0, 0, 0, 0, time.UTC), Payee: "Power", Amount: usd(-200_00)},
	)
	if _, err := api.SetCleared(ctx, "back-chk", true, "jan10", "feb10"); err != nil {
		t.Fatal(err)
	}
	feb28 := time.Date(2026, time.February, 28, 0, 0, 0, 0, time.UTC)
	bal700 := usd(700_00)
	if _, err := api.FinishReconciliation(ctx, "back-chk", accounts.Finish{Statement: accounts.Statement{Day: feb28, Balance: &bal700}}); err != nil {
		t.Fatal(err)
	}

	// Now compare against Jan 31 ($900), strictly BEFORE Feb 28!
	f.Clock.Set(time.Date(2026, time.March, 5, 13, 0, 0, 0, time.UTC))
	jan31 := time.Date(2026, time.January, 31, 0, 0, 0, 0, time.UTC)
	bal900 := usd(900_00)
	stJan := accounts.Statement{Day: jan31, Balance: &bal900}
	rec, err := api.Reconciliation(ctx, "back-chk", &stJan)
	if err != nil {
		t.Fatal(err)
	}
	if !rec.Matches || rec.Cleared != usd(900_00) {
		t.Fatalf("Jan 31 match = %+v", rec)
	}
	if !rec.Period.First.IsZero() || rec.Period.Opening != usd(1_000_00) || rec.Period.Out != usd(100_00) || rec.Period.Closing != usd(900_00) {
		t.Fatalf("Jan 31 Period = %+v, want First=0 Opening=100000 Out=10000 Closing=90000", rec.Period)
	}
	if _, err := api.FinishReconciliation(ctx, "back-chk", accounts.Finish{Statement: stJan, After: &rec.After}); err != nil {
		t.Fatal(err)
	}
	acc := record(t, f, kernel.Accounts, "back-chk")
	if !acc.BalanceAsOf.Equal(feb28) {
		t.Fatalf("BalanceAsOf moved backward to %v, want %v", acc.BalanceAsOf, feb28)
	}
	if len(acc.Reconciliations) != 2 || !acc.Reconciliations[0].Through().Equal(jan31) || !acc.Reconciliations[1].Through().Equal(feb28) {
		t.Fatalf("Reconciliations = %+v", acc.Reconciliations)
	}
	after, err := api.Reconciliation(ctx, "back-chk", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.History) != 2 || !after.History[0].Day.Equal(feb28) || !after.History[1].Day.Equal(jan31) {
		t.Fatalf("History (newest first) = %+v", after.History)
	}
}

// 4. Statement with a correction, reopened, edited, and finished again (plus Undo exactness).
func TestStatementWithCorrectionReopenedAndFinishedAgain(t *testing.T) {
	ctx := t.Context()
	f, api := household(t, ruled)
	f.Clock.Set(time.Date(2026, time.May, 10, 12, 0, 0, 0, time.UTC))

	chk := asset("reo-chk", "Reopen Checking", domain.TypeChecking)
	chk.OpeningBalance = usd(1_000_00)
	kerneltest.Seed(t, f, kernel.Accounts, chk)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "e1", AccountID: "reo-chk", Date: time.Date(2026, time.May, 2, 0, 0, 0, 0, time.UTC), Payee: "Shop", Amount: usd(-150_00)},
	)

	may5 := time.Date(2026, time.May, 5, 0, 0, 0, 0, time.UTC)
	bal825 := usd(825_00)
	st := accounts.Statement{Day: may5, Balance: &bal825}
	if _, err := api.KeepStatement(ctx, "reo-chk", st); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetCleared(ctx, "reo-chk", true, "e1"); err != nil {
		t.Fatal(err)
	}
	rec, err := api.Reconciliation(ctx, "reo-chk", nil)
	if err != nil || rec.Difference != usd(-25_00) {
		t.Fatalf("before adjust: %+v (%v)", rec, err)
	}
	if _, err := api.AdjustToStatement(ctx, "reo-chk", accounts.Adjustment{
		EntryID: "fee1", Statement: st, Difference: rec.Difference, Description: "Statement correction",
	}); err != nil {
		t.Fatal(err)
	}
	ready, err := api.Reconciliation(ctx, "reo-chk", nil)
	if err != nil || !ready.Matches {
		t.Fatalf("ready = %+v (%v)", ready, err)
	}
	if _, err := api.FinishReconciliation(ctx, "reo-chk", accounts.Finish{Statement: st, After: &ready.After}); err != nil {
		t.Fatal(err)
	}
	bal1, _ := api.Balance(ctx, "reo-chk")
	if bal1.Now != usd(825_00) {
		t.Fatalf("balance after finish 1 = %v, want $825", bal1.Now)
	}

	// Reopen: balance MUST stay $825, history becomes empty, resumed statement is May 5 / $825, and Matches is STILL true!
	beforeReopen := f.Store.Dump()
	reoRec, err := api.ReopenReconciliation(ctx, "reo-chk", may5)
	if err != nil {
		t.Fatal(err)
	}
	bal2, _ := api.Balance(ctx, "reo-chk")
	if bal2.Now != usd(825_00) {
		t.Fatalf("balance after reopen = %v, want $825", bal2.Now)
	}
	resumed, err := api.Reconciliation(ctx, "reo-chk", nil)
	if err != nil || !resumed.Resumed || !resumed.Matches || resumed.Cleared != usd(825_00) || len(resumed.History) != 0 {
		t.Fatalf("resumed after reopen = %+v (%v)", resumed, err)
	}
	// Undo reopen restores finished match identically!
	if _, err := f.Kernel.Undo(ctx, reoRec); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), beforeReopen) {
		t.Fatal("undo of reopen did not restore exact state")
	}
	// Reopen again, finish again: balance stays $825 and match holds!
	if _, err := api.ReopenReconciliation(ctx, "reo-chk", may5); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(time.Date(2026, time.May, 10, 13, 0, 0, 0, time.UTC))
	if _, err := api.FinishReconciliation(ctx, "reo-chk", accounts.Finish{Statement: st, After: &resumed.After}); err != nil {
		t.Fatal(err)
	}
	bal3, _ := api.Balance(ctx, "reo-chk")
	if bal3.Now != usd(825_00) {
		t.Fatalf("balance after finish 2 = %v, want $825", bal3.Now)
	}
	acc := record(t, f, kernel.Accounts, "reo-chk")
	if len(acc.Reconciliations) != 1 || !reconcile.Holds(acc, kerneltest.All(t, f, kernel.Transactions), acc.Reconciliations[0]) {
		t.Fatalf("re-finished reconciliation does not hold: %+v", acc.Reconciliations)
	}
}

// 5. Entries added (uncleared vs cleared), changed, deleted, and undone inside a matched period.
func TestEntriesAddedChangedDeletedAndUndoneInsideMatchedPeriod(t *testing.T) {
	ctx := t.Context()
	f, api := household(t, ruled)
	f.Clock.Set(time.Date(2026, time.May, 15, 12, 0, 0, 0, time.UTC))

	chk := asset("in-chk", "Inside Checking", domain.TypeChecking)
	chk.OpeningBalance = usd(1_000_00)
	kerneltest.Seed(t, f, kernel.Accounts, chk)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "p1", AccountID: "in-chk", Date: time.Date(2026, time.May, 3, 0, 0, 0, 0, time.UTC), Payee: "Cafe", Amount: usd(-25_00)},
		domain.Transaction{ID: "p2", AccountID: "in-chk", Date: time.Date(2026, time.May, 8, 0, 0, 0, 0, time.UTC), Payee: "Market", Amount: usd(-75_00)},
	)
	if _, err := api.SetCleared(ctx, "in-chk", true, "p1", "p2"); err != nil {
		t.Fatal(err)
	}
	may10 := time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC)
	bal900 := usd(900_00)
	if _, err := api.FinishReconciliation(ctx, "in-chk", accounts.Finish{Statement: accounts.Statement{Day: may10, Balance: &bal900}}); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(time.Date(2026, time.May, 15, 13, 0, 0, 0, time.UTC))

	// A. Adding an UNCLEARED entry inside the matched period (May 5) leaves the finished match intact!
	addUncleared, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.add-uncleared", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "late-check", AccountID: "in-chk", Date: time.Date(2026, time.May, 5, 0, 0, 0, 0, time.UTC),
			Payee: "Uncleared Check", Amount: usd(-40_00), Cleared: false,
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(record(t, f, kernel.Accounts, "in-chk").Reconciliations) != 1 {
		t.Fatal("adding an uncleared entry inside a matched period unexpectedly reopened the match")
	}
	if bal, _ := api.Balance(ctx, "in-chk"); bal.Now != usd(860_00) {
		t.Fatalf("balance after adding uncleared = %v, want $860", bal.Now)
	}
	// Undoing the uncleared entry restores $900 and keeps the match.
	if _, err := f.Kernel.Undo(ctx, addUncleared); err != nil {
		t.Fatal(err)
	}
	if bal, _ := api.Balance(ctx, "in-chk"); bal.Now != usd(900_00) || len(record(t, f, kernel.Accounts, "in-chk").Reconciliations) != 1 {
		t.Fatalf("after undo uncleared: bal=%v recs=%d", bal.Now, len(record(t, f, kernel.Accounts, "in-chk").Reconciliations))
	}

	// B. Adding a CLEARED entry inside the matched period with ClearedAt <= match.At (or zero ClearedAt) reopens the match,
	// while Undo restores the match and balance to $900!
	addCleared, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.add-cleared", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Transactions, domain.Transaction{
			ID: "back-cleared", AccountID: "in-chk", Date: time.Date(2026, time.May, 6, 0, 0, 0, 0, time.UTC),
			Payee: "Missed Charge", Amount: usd(-10_00), Cleared: true,
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(record(t, f, kernel.Accounts, "in-chk").Reconciliations) != 0 {
		t.Fatal("adding an already-cleared entry inside matched period did not reopen the match")
	}
	if _, err := f.Kernel.Undo(ctx, addCleared); err != nil {
		t.Fatal(err)
	}
	if len(record(t, f, kernel.Accounts, "in-chk").Reconciliations) != 1 {
		t.Fatal("undoing cleared entry did not restore the match")
	}

	// C. Editing a matched entry's amount reopens the match with Difference = old - new; Undo restores it.
	editRec, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.edit", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		row, err := kernel.Require(tx, kernel.Transactions, "p1")
		if err != nil {
			return err
		}
		row.Amount = usd(-35_00) // -$10 more spent
		return kernel.Put(tx, kernel.Transactions, row)
	}})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := api.Reconciliation(ctx, "in-chk", nil)
	if err != nil || !reopened.Resumed || reopened.Difference != usd(10_00) || len(reopened.History) != 0 {
		t.Fatalf("after editing p1 amount: %+v (%v)", reopened, err)
	}
	if _, err := f.Kernel.Undo(ctx, editRec); err != nil {
		t.Fatal(err)
	}
	if len(record(t, f, kernel.Accounts, "in-chk").Reconciliations) != 1 {
		t.Fatal("undoing edit did not restore match")
	}

	// D. Deleting a matched entry reopens the match with Difference = -deletedAmount; Undo restores it.
	delRec, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.delete", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, "p2")
		return err
	}})
	if err != nil {
		t.Fatal(err)
	}
	reopenedDel, err := api.Reconciliation(ctx, "in-chk", nil)
	if err != nil || !reopenedDel.Resumed || reopenedDel.Difference != usd(-75_00) || len(reopenedDel.History) != 0 {
		t.Fatalf("after deleting p2: %+v (%v)", reopenedDel, err)
	}
	if _, err := f.Kernel.Undo(ctx, delRec); err != nil {
		t.Fatal(err)
	}
	if bal, _ := api.Balance(ctx, "in-chk"); bal.Now != usd(900_00) || len(record(t, f, kernel.Accounts, "in-chk").Reconciliations) != 1 {
		t.Fatalf("after undo delete: bal=%v recs=%d", bal.Now, len(record(t, f, kernel.Accounts, "in-chk").Reconciliations))
	}
}
