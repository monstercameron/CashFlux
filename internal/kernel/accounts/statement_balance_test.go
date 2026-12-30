// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Somebody adds an account with $500 (what the bank shows today), then imports older payments (+$1,000 and -$700);
// the balance stays $500 by a correction of -$300 for the day. Matching with the bank's statement of $500 agrees that
// the account held $500 with everything up to that day: the entries up to that day are offered ticked, the correction
// stays as a cleared statement adjustment, and the balance stays $500.
func TestStatementAgreeingWithSaidBalanceKeepsCorrectionAndOffersTicks(t *testing.T) {
	f, api := giro(t, accounts.Start{Amount: usd(500_00)})
	ctx := t.Context()
	today := f.Clock.Now()
	writes(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay", AccountID: "wallet", Date: today.AddDate(0, 0, -8), Payee: "Employer", Amount: usd(1_000_00), Source: domain.TxnSourceImported},
		true,
	)
	writes(t, f, kernel.Transactions,
		domain.Transaction{ID: "rent", AccountID: "wallet", Date: today.AddDate(0, 0, -5), Payee: "Landlord", Amount: usd(-700_00), Source: domain.TxnSourceImported},
		true,
	)
	walletHolds(t, api, "after imports", 500_00)

	bal := usd(500_00)
	stmt := accounts.Statement{Balance: &bal, Day: today}

	// Even before KeepStatement, Reconciliation must NOT falsely say it matches with nothing ticked.
	raw, err := api.Reconciliation(ctx, "wallet", &stmt)
	if err != nil {
		t.Fatal(err)
	}
	if raw.Matches {
		t.Fatalf("Reconciliation before ticking reported Matches=true (cleared=%v, diff=%v, open=%d)", raw.Cleared, raw.Difference, len(raw.Open))
	}
	if !raw.KeepingCorrections || raw.Cleared != usd(200_00) || raw.Difference != usd(300_00) || !raw.AllFit || raw.Today != usd(500_00) || raw.After != usd(500_00) {
		t.Fatalf("raw reconciliation = %+v", raw)
	}

	// KeepStatement offers the entries up to that day ticked.
	if _, err := api.KeepStatement(ctx, "wallet", stmt); err != nil {
		t.Fatal(err)
	}
	offered, err := api.Reconciliation(ctx, "wallet", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !offered.Matches || !offered.KeepingCorrections || len(offered.Open) != 0 || len(offered.Ticked) != 2 || offered.Cleared != usd(500_00) || offered.After != usd(500_00) {
		t.Fatalf("offered reconciliation = %+v", offered)
	}

	// Finishing keeps the correction as a cleared statement adjustment and leaves today's balance at $500.
	beforeFinish := f.Store.Dump()
	done, err := api.FinishReconciliation(ctx, "wallet", accounts.Finish{Statement: stmt, After: &offered.After})
	if err != nil {
		t.Fatal(err)
	}
	if done.Replaced != 0 {
		t.Fatalf("Replaced = %d, want 0 (correction stays)", done.Replaced)
	}
	walletHolds(t, api, "after finishing statement", 500_00)

	// The kept correction belongs to the statement like one from AdjustToStatement and the match holds.
	acc := record(t, f, kernel.Accounts, "wallet")
	rows := kerneltest.All(t, f, kernel.Transactions)
	if len(acc.Reconciliations) != 1 || !reconcile.Holds(acc, rows, acc.Reconciliations[0]) {
		t.Fatalf("finished match does not hold: %+v", acc.Reconciliations)
	}
	var keptAdj []domain.Transaction
	for _, r := range rows {
		if r.AccountID != "wallet" {
			continue
		}
		if r.IsBalanceCheckpoint() {
			t.Errorf("provisional checkpoint still present after finish: %+v", r)
		}
		if r.CorrectsBalance() {
			keptAdj = append(keptAdj, r)
		}
	}
	if len(keptAdj) != 1 || keptAdj[0].Amount != usd(-300_00) || !keptAdj[0].Cleared || !keptAdj[0].OnlyCorrects() || keptAdj[0].ExcludeFromReports {
		t.Fatalf("kept adjustment = %+v", keptAdj)
	}

	// Undo of Finish restores the checkpoint, SaidBalances, and history bit-for-bit.
	if _, err := f.Kernel.Undo(ctx, done.Receipt); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), beforeFinish) {
		t.Fatal("undo of finish did not restore store")
	}
}

// Whoever knows of a payment that the bank does not have yet can take its tick away, and then the form says what that changes.
func TestUntickingPaymentOnSaidBalanceStatementUpdatesDifferenceAndAfterAdjust(t *testing.T) {
	f, api := giro(t, accounts.Start{Amount: usd(500_00)})
	ctx := t.Context()
	today := f.Clock.Now()
	writes(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay", AccountID: "wallet", Date: today.AddDate(0, 0, -8), Payee: "Employer", Amount: usd(1_000_00), Source: domain.TxnSourceImported},
		true,
	)
	writes(t, f, kernel.Transactions,
		domain.Transaction{ID: "rent", AccountID: "wallet", Date: today.AddDate(0, 0, -5), Payee: "Landlord", Amount: usd(-700_00), Source: domain.TxnSourceImported},
		true,
	)
	bal := usd(500_00)
	stmt := accounts.Statement{Balance: &bal, Day: today}
	if _, err := api.KeepStatement(ctx, "wallet", stmt); err != nil {
		t.Fatal(err)
	}
	// Untick pay (+$1,000): bank doesn't have it yet.
	if _, err := api.SetCleared(ctx, "wallet", false, "pay"); err != nil {
		t.Fatal(err)
	}
	afterUntick, err := api.Reconciliation(ctx, "wallet", nil)
	if err != nil {
		t.Fatal(err)
	}
	if afterUntick.Matches || afterUntick.Difference != usd(1_000_00) || afterUntick.Today != usd(500_00) || afterUntick.AfterAdjust != usd(1_500_00) {
		t.Fatalf("after unticking pay: %+v", afterUntick)
	}
	// Book the difference (+$1,000) and finish: today's balance becomes $1,500 ($500 statement + $1,000 unticked deposit).
	if _, err := api.AdjustToStatement(ctx, "wallet", accounts.Adjustment{EntryID: "adj1", Statement: stmt, Difference: afterUntick.Difference, Description: "Statement correction"}); err != nil {
		t.Fatal(err)
	}
	ready, err := api.Reconciliation(ctx, "wallet", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !ready.Matches || ready.Today != usd(1_500_00) || ready.After != usd(1_500_00) {
		t.Fatalf("after AdjustToStatement: %+v", ready)
	}
	if _, err := api.FinishReconciliation(ctx, "wallet", accounts.Finish{Statement: stmt, After: &ready.After}); err != nil {
		t.Fatal(err)
	}
	walletHolds(t, api, "after finish with unticked deposit", 1_500_00)
	acc := record(t, f, kernel.Accounts, "wallet")
	if !reconcile.Holds(acc, kerneltest.All(t, f, kernel.Transactions), acc.Reconciliations[0]) {
		t.Fatal("finished match does not hold after untick + adjust")
	}
}

// When the statement disagrees with a prior balance correction, Reconciliation reports the exact balance after Finish,
// and FinishReconciliation refuses a stale After expectation.
func TestStatementDisagreeingWithSaidBalanceReportsAfterAndGuardsStale(t *testing.T) {
	f, api := giro(t, accounts.Start{Amount: usd(500_00)})
	ctx := t.Context()
	today := f.Clock.Now()
	writes(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay", AccountID: "wallet", Date: today.AddDate(0, 0, -8), Payee: "Employer", Amount: usd(1_000_00), Source: domain.TxnSourceImported},
		true,
	)
	writes(t, f, kernel.Transactions,
		domain.Transaction{ID: "rent", AccountID: "wallet", Date: today.AddDate(0, 0, -5), Payee: "Landlord", Amount: usd(-700_00), Source: domain.TxnSourceImported},
		true,
	)
	// Statement says $800 (disagrees with $500 said balance).
	bal := usd(800_00)
	stmt := accounts.Statement{Balance: &bal, Day: today}
	if _, err := api.SetCleared(ctx, "wallet", true, "pay", "rent"); err != nil {
		t.Fatal(err)
	}
	got, err := api.Reconciliation(ctx, "wallet", &stmt)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Matches || got.KeepingCorrections || got.Today != usd(500_00) || got.After != usd(800_00) {
		t.Fatalf("reconciliation = %+v", got)
	}
	stale := usd(500_00)
	if _, err := api.FinishReconciliation(ctx, "wallet", accounts.Finish{Statement: stmt, After: &stale}); err != kernel.ErrConflict {
		t.Fatalf("stale After: got %v, want ErrConflict", err)
	}
	if _, err := api.FinishReconciliation(ctx, "wallet", accounts.Finish{Statement: stmt, After: &got.After}); err != nil {
		t.Fatal(err)
	}
	walletHolds(t, api, "after finish agreeing to $800", 800_00)
}

// A statement on a later day that equals what the page shows because of an earlier said balance keeps the correction too.
func TestStatementOnLaterDayMatchingPageBalanceFromSaidBalance(t *testing.T) {
	f, api := giro(t, accounts.Start{Amount: usd(500_00)})
	ctx := t.Context()
	startDay := f.Clock.Now()
	writes(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay", AccountID: "wallet", Date: startDay.AddDate(0, 0, -8), Payee: "Employer", Amount: usd(1_000_00), Source: domain.TxnSourceImported},
		true,
	)
	writes(t, f, kernel.Transactions,
		domain.Transaction{ID: "rent", AccountID: "wallet", Date: startDay.AddDate(0, 0, -5), Payee: "Landlord", Amount: usd(-700_00), Source: domain.TxnSourceImported},
		true,
	)
	// Two days pass and a coffee is bought on day+1.
	later := startDay.AddDate(0, 0, 2)
	f.Clock.Set(later)
	writes(t, f, kernel.Transactions,
		domain.Transaction{ID: "coffee", AccountID: "wallet", Date: startDay.AddDate(0, 0, 1), Payee: "Cafe", Amount: usd(-20_00)},
		true,
	)
	walletHolds(t, api, "on day+2", 480_00)

	bal := usd(480_00)
	stmt := accounts.Statement{Balance: &bal, Day: later}
	if _, err := api.KeepStatement(ctx, "wallet", stmt); err != nil {
		t.Fatal(err)
	}
	got, err := api.Reconciliation(ctx, "wallet", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Matches || !got.KeepingCorrections || len(got.Ticked) != 3 || got.Today != usd(480_00) || got.After != usd(480_00) {
		t.Fatalf("later day match = %+v", got)
	}
	if _, err := api.FinishReconciliation(ctx, "wallet", accounts.Finish{Statement: stmt, After: &got.After}); err != nil {
		t.Fatal(err)
	}
	walletHolds(t, api, "after finish on day+2", 480_00)
	// Also test debt account (negative-owed and positive-owed) with Start.Now + imports + statement.
	for _, sign := range []domain.LiabilitySign{domain.LiabilityNegativeOwed, domain.LiabilityPositiveOwed} {
		t.Run(string(sign), func(t *testing.T) {
			f2, api2 := household(t, ruled)
			d := wallet()
			d.ID, d.Name, d.Type = "cc", "Travel Card", domain.TypeCreditCard
			d.Opening, d.Start = money.Money{}, &accounts.Start{Amount: usd(500_00), Owed: true, Now: true}
			if _, err := api2.Add(t.Context(), d); err != nil {
				t.Fatal(err)
			}
			if sign == domain.LiabilityPositiveOwed {
				acc := record(t, f2, kernel.Accounts, "cc")
				acc.LiabilitySign = domain.LiabilityPositiveOwed
				acc.OpeningBalance = usd(500_00)
				kerneltest.Seed(t, f2, kernel.Accounts, acc)
			}
			now2 := f2.Clock.Now()
			conv := reconcile.ConventionFor(record(t, f2, kernel.Accounts, "cc"))
			writes(t, f2, kernel.Transactions,
				domain.Transaction{ID: "charge", AccountID: "cc", Date: now2.AddDate(0, 0, -4), Payee: "Store", Amount: usd(reconcile.Stored(-200_00, conv)), Source: domain.TxnSourceImported},
				true,
			)
			writes(t, f2, kernel.Transactions,
				domain.Transaction{ID: "pmt", AccountID: "cc", Date: now2.AddDate(0, 0, -2), Payee: "Payment", Amount: usd(reconcile.Stored(50_00, conv)), Source: domain.TxnSourceImported},
				true,
			)
			owed := usd(500_00)
			st := accounts.Statement{Balance: &owed, Owed: true, Day: now2}
			if _, err := api2.KeepStatement(t.Context(), "cc", st); err != nil {
				t.Fatal(err)
			}
			rec, err := api2.Reconciliation(t.Context(), "cc", nil)
			if err != nil {
				t.Fatal(err)
			}
			if !rec.Matches || !rec.KeepingCorrections || len(rec.Ticked) != 2 || rec.Today != usd(-500_00) || rec.After != usd(-500_00) {
				t.Fatalf("card reconciliation = %+v", rec)
			}
			if _, err := api2.FinishReconciliation(t.Context(), "cc", accounts.Finish{Statement: st, After: &rec.After}); err != nil {
				t.Fatal(err)
			}
			gotBal, err := api2.Balance(t.Context(), "cc")
			if err != nil || gotBal.Now != usd(-500_00) {
				t.Fatalf("card balance after finish = %v (%v), want -$500", gotBal.Now, err)
			}
			acc := record(t, f2, kernel.Accounts, "cc")
			if !reconcile.Holds(acc, kerneltest.All(t, f2, kernel.Transactions), acc.Reconciliations[0]) {
				t.Fatal("card reconciliation does not hold")
			}
		})
	}
}

// ReplacingCorrections is set only when finishing the statement removes an earlier provisional
// balance correction, and stays false when there is no correction or when the statement keeps it.
func TestReconciliationReplacingCorrections(t *testing.T) {
	f, api := household(t, ruled)
	ctx := t.Context()
	today := f.Clock.Now()

	// Account without provisional corrections: ReplacingCorrections is false even when off.
	plain := usd(2_441_18)
	rec, err := api.Reconciliation(ctx, "checking", &accounts.Statement{Balance: &plain, Day: today})
	if err != nil {
		t.Fatal(err)
	}
	if rec.ReplacingCorrections {
		t.Errorf("plain account without corrections: ReplacingCorrections = true, want false")
	}

	// Account with a provisional correction on today: false when keeping it, true when replacing it.
	if _, err := api.SetBalance(ctx, "checking", accounts.BalanceUpdate{EntryID: "chk1", Target: usd(2_500_00), Description: "Balance correction"}); err != nil {
		t.Fatal(err)
	}
	same := usd(2_500_00)
	kept, err := api.Reconciliation(ctx, "checking", &accounts.Statement{Balance: &same, Day: today})
	if err != nil {
		t.Fatal(err)
	}
	if !kept.KeepingCorrections || kept.ReplacingCorrections {
		t.Errorf("matching said balance: Keeping=%v Replacing=%v, want true/false", kept.KeepingCorrections, kept.ReplacingCorrections)
	}
	other := usd(2_450_00)
	replaced, err := api.Reconciliation(ctx, "checking", &accounts.Statement{Balance: &other, Day: today})
	if err != nil {
		t.Fatal(err)
	}
	if replaced.KeepingCorrections || !replaced.ReplacingCorrections {
		t.Errorf("disagreeing statement: Keeping=%v Replacing=%v, want false/true", replaced.KeepingCorrections, replaced.ReplacingCorrections)
	}
}

// Paper-worked statement matching boundary cases:
// 1. Two statements with the same last day (Feb 28, Mar 10 -> re-matching Mar 10 keeps First=Mar 1, non-empty Period).
// 2. Statement one day after the last one (Jan 31 -> Feb 1 gives single-day period Feb 1..Feb 1).
// 3. Statement matched again after reopening (reopen Mar 10 -> First=Mar 1 -> finish again).
// 4. Statement for a day in the middle of an earlier period (Dec 31, Feb 28 -> match Jan 31 gives First=Jan 1, excludes Feb).
// 5. Entries on boundary days (unticked entry on prev statement day remains open; entry on statement day is in period; entry after is Later).
func TestStatementPeriodAllBoundaryCases(t *testing.T) {
	f, api := household(t, ruled)
	ctx := t.Context()
	f.Clock.Set(time.Date(2026, time.March, 15, 12, 0, 0, 0, time.UTC))

	chk := asset("bnd-chk", "Boundary Checking", domain.TypeChecking)
	chk.OpeningBalance = usd(1_000_00)
	kerneltest.Seed(t, f, kernel.Accounts, chk)

	d := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
	dec31 := time.Date(2025, time.December, 31, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "jan15", AccountID: "bnd-chk", Date: d(1, 15), Payee: "Jan Rent", Amount: usd(-100_00)},
		domain.Transaction{ID: "jan31-open", AccountID: "bnd-chk", Date: d(1, 31), Payee: "Jan31 Check", Amount: usd(-25_00)},
		domain.Transaction{ID: "feb01", AccountID: "bnd-chk", Date: d(2, 1), Payee: "Feb1 Coffee", Amount: usd(-10_00)},
		domain.Transaction{ID: "feb28", AccountID: "bnd-chk", Date: d(2, 28), Payee: "Feb28 Shop", Amount: usd(-40_00)},
		domain.Transaction{ID: "mar05", AccountID: "bnd-chk", Date: d(3, 5), Payee: "Mar5 Groceries", Amount: usd(-60_00)},
		domain.Transaction{ID: "mar10", AccountID: "bnd-chk", Date: d(3, 10), Payee: "Mar10 Late", Amount: usd(-15_00)},
		domain.Transaction{ID: "mar11", AccountID: "bnd-chk", Date: d(3, 11), Payee: "Mar11 Next", Amount: usd(-20_00)},
	)

	// Seed Dec 31 ($1,000) and Feb 28 ($850: jan15 + feb01 + feb28 cleared, jan31-open still open!).
	b1000 := usd(1_000_00)
	if _, err := api.FinishReconciliation(ctx, "bnd-chk", accounts.Finish{Statement: accounts.Statement{Day: dec31, Balance: &b1000}}); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(time.Date(2026, time.March, 15, 13, 0, 0, 0, time.UTC))
	if _, err := api.SetCleared(ctx, "bnd-chk", true, "jan15", "feb01", "feb28"); err != nil {
		t.Fatal(err)
	}
	b850 := usd(850_00)
	if _, err := api.FinishReconciliation(ctx, "bnd-chk", accounts.Finish{Statement: accounts.Statement{Day: d(2, 28), Balance: &b850}}); err != nil {
		t.Fatal(err)
	}

	// Case 4: Statement for a day in the middle of an earlier period (Jan 31 between Dec 31 and Feb 28).
	f.Clock.Set(time.Date(2026, time.March, 15, 14, 0, 0, 0, time.UTC))
	b900 := usd(900_00)
	mid, err := api.Reconciliation(ctx, "bnd-chk", &accounts.Statement{Day: d(1, 31), Balance: &b900})
	if err != nil {
		t.Fatal(err)
	}
	if !mid.Matches || mid.Cleared != usd(900_00) || len(mid.Open) != 1 || mid.Open[0].ID != "jan31-open" {
		t.Fatalf("Case 4 middle period match = %+v", mid)
	}
	if !mid.Period.First.Equal(d(1, 1)) || mid.Period.Opening != usd(1_000_00) || mid.Period.Out != usd(125_00) || mid.Period.Closing != usd(875_00) {
		t.Fatalf("Case 4 middle Period = %+v, want First=2026-01-01 Opening=100000 Out=12500 Closing=87500", mid.Period)
	}
	if _, err := api.FinishReconciliation(ctx, "bnd-chk", accounts.Finish{Statement: accounts.Statement{Day: d(1, 31), Balance: &b900}}); err != nil {
		t.Fatal(err)
	}

	// Case 2 & 5: Statement one day after Jan 31 (Feb 1) + entries on boundary days (Jan 31 unticked, Feb 1 on day).
	f.Clock.Set(time.Date(2026, time.March, 15, 15, 0, 0, 0, time.UTC))
	oneDay, err := api.Reconciliation(ctx, "bnd-chk", &accounts.Statement{Day: d(2, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if !oneDay.Period.First.Equal(d(2, 1)) || oneDay.Period.Opening != usd(875_00) || oneDay.Period.Out != usd(10_00) || oneDay.Period.Closing != usd(865_00) {
		t.Fatalf("Case 2 one-day Period = %+v, want First=2026-02-01 Opening=87500 Out=1000 Closing=86500", oneDay.Period)
	}
	if len(oneDay.Open) != 1 || oneDay.Open[0].ID != "jan31-open" {
		t.Fatalf("Case 5 boundary unticked Jan 31 entry missing from Feb 1 Open: %+v", oneDay.Open)
	}

	// Case 1 & 5: Match Mar 10 with mar05 cleared ($790), then re-open matching for the SAME last day Mar 10 (with mar10 still open and mar11 Later)!
	if _, err := api.SetCleared(ctx, "bnd-chk", true, "mar05"); err != nil {
		t.Fatal(err)
	}
	b790 := usd(790_00)
	if _, err := api.FinishReconciliation(ctx, "bnd-chk", accounts.Finish{Statement: accounts.Statement{Day: d(3, 10), Balance: &b790}}); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(time.Date(2026, time.March, 15, 16, 0, 0, 0, time.UTC))
	b775 := usd(775_00)
	sameDay, err := api.Reconciliation(ctx, "bnd-chk", &accounts.Statement{Day: d(3, 10), Balance: &b775})
	if err != nil {
		t.Fatal(err)
	}
	if !sameDay.Period.First.Equal(d(3, 1)) {
		t.Fatalf("Case 1 same-day Period.First = %s, want 2026-03-01 (must never be after statement day 2026-03-10)", sameDay.Period.First.Format(time.DateOnly))
	}
	if sameDay.Period.Opening != usd(825_00) || sameDay.Period.Out != usd(75_00) || sameDay.Period.Closing != usd(750_00) {
		t.Fatalf("Case 1 same-day Period = %+v, want Opening=82500 Out=7500 Closing=75000", sameDay.Period)
	}
	if sameDay.Later != 1 {
		t.Fatalf("Case 5 Later = %d, want 1 (mar11)", sameDay.Later)
	}

	// Case 3: Reopen Mar 10 -> Period still starts Mar 1 -> finish again.
	if _, err := api.ReopenReconciliation(ctx, "bnd-chk", d(3, 10)); err != nil {
		t.Fatal(err)
	}
	resumed, err := api.Reconciliation(ctx, "bnd-chk", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !resumed.Resumed || !resumed.Period.First.Equal(d(3, 1)) || !resumed.Matches {
		t.Fatalf("Case 3 reopened = %+v", resumed)
	}
	if _, err := api.FinishReconciliation(ctx, "bnd-chk", accounts.Finish{Statement: accounts.Statement{Day: d(3, 10), Balance: &b790}}); err != nil {
		t.Fatal(err)
	}
}
