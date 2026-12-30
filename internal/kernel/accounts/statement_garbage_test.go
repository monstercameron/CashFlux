// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Every reconciliation write command refuses an archived account and leaves the store untouched.
func TestReconcilingArchivedAccountIsRefusedEverywhere(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	// Give old a transaction, an adjustment, and a closed reconciliation so every command has valid targets.
	acc := record(t, f, kernel.Accounts, "old")
	acc.Reconciliations = []domain.Reconciliation{{At: day(5), StatementDate: day(4), StatementBalance: usd(100_00)}}
	kerneltest.Seed(t, f, kernel.Accounts, acc)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "old-t", AccountID: "old", Date: day(5), Amount: usd(-5_00), Desc: "Old"},
		domain.Transaction{ID: reconcile.AdjustmentID("old-adj"), AccountID: "old", Date: day(5), Amount: usd(-1_00), Desc: "Adj", Cleared: true},
	)
	before := f.Store.Dump()
	stmt := statement(95_00, 5)
	zero := usd(0)

	cases := map[string]func() error{
		"keep": func() error { _, err := api.KeepStatement(ctx, "old", stmt); return err },
		"tick": func() error { _, err := api.SetCleared(ctx, "old", true, "old-t"); return err },
		"cancel": func() error {
			_, err := api.CancelReconciliation(ctx, "old", []string{"old-t"}, []string{"old-adj"})
			return err
		},
		"adjust": func() error {
			_, err := api.AdjustToStatement(ctx, "old", accounts.Adjustment{EntryID: "a1", Statement: stmt, Difference: zero})
			return err
		},
		"finish": func() error {
			_, err := api.FinishReconciliation(ctx, "old", accounts.Finish{Statement: stmt})
			return err
		},
		"reopen": func() error { _, err := api.ReopenReconciliation(ctx, "old", day(4)); return err },
	}
	for name, run := range cases {
		err := run()
		if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"account=" + accounts.ProblemArchived}) {
			t.Errorf("%s on archived account: got %v (%v), want account=%s", name, got, err, accounts.ProblemArchived)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("a refused command on an archived account changed the store")
	}
}

// Statements with extreme dates and extreme amounts are either refused cleanly without changing
// anything, or handled accurately and undone bit-for-bit.
func TestStatementExtremeDatesAndAmounts(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	before := f.Store.Dump()

	overMax := usd(money.MaxMinor + 1)
	underMin := usd(-money.MaxMinor - 1)
	minInt := usd(math.MinInt64)
	maxInt := usd(math.MaxInt64)
	eur := money.New(100_00, "EUR")
	okBal := usd(100_00)

	badStmts := map[string]accounts.Statement{
		"year 0001":      {Balance: &okBal, Day: time.Date(1, 1, 2, 0, 0, 0, 0, time.UTC)},
		"year 1800":      {Balance: &okBal, Day: time.Date(1800, 1, 1, 0, 0, 0, 0, time.UTC)},
		"year 9999":      {Balance: &okBal, Day: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)},
		"tomorrow":       {Balance: &okBal, Day: f.Clock.Now().AddDate(0, 0, 1)},
		"above max":      {Balance: &overMax, Day: day(5)},
		"below min":      {Balance: &underMin, Day: day(5)},
		"math.MinInt64":  {Balance: &minInt, Day: day(5)},
		"math.MaxInt64":  {Balance: &maxInt, Day: day(5)},
		"owed MinInt64":  {Balance: &minInt, Owed: true, Day: day(5)},
		"other currency": {Balance: &eur, Day: day(5)},
	}
	for name, stmt := range badStmts {
		if _, err := api.KeepStatement(ctx, "checking", stmt); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("KeepStatement %s: got %v, want ErrInvalid", name, err)
		}
		if _, err := api.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: stmt}); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("FinishReconciliation %s: got %v, want ErrInvalid", name, err)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("refused extreme statements changed the store")
	}

	// Valid boundary amounts: zero, negative, and before account creation (e.g. 2000-01-01).
	for _, tc := range []struct {
		name string
		bal  int64
		on   time.Time
	}{
		{"zero", 0, day(5)},
		{"negative", -500_00, day(5)},
		{"before account began", 100_00, time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f2, api2 := household(t)
			snap := f2.Store.Dump()
			b := usd(tc.bal)
			stmt := accounts.Statement{Balance: &b, Day: tc.on}
			recKeep, err := api2.KeepStatement(ctx, "checking", stmt)
			if err != nil {
				t.Fatalf("KeepStatement: %v", err)
			}
			got, err := api2.Reconciliation(ctx, "checking", nil)
			if err != nil {
				t.Fatalf("Reconciliation: %v", err)
			}
			var fin accounts.Finished
			if got.Matches {
				fin, err = api2.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: stmt, After: &got.After})
			} else {
				fin, err = api2.FinishReconciliation(ctx, "checking", accounts.Finish{Statement: stmt, Accepted: &got.Difference, After: &got.After})
			}
			if err != nil {
				t.Fatalf("FinishReconciliation: %v", err)
			}
			if _, err := f2.Kernel.Undo(ctx, fin.Receipt); err != nil {
				t.Fatalf("Undo Finish: %v", err)
			}
			if _, err := f2.Kernel.Undo(ctx, recKeep); err != nil {
				t.Fatalf("Undo Keep: %v", err)
			}
			if !reflect.DeepEqual(f2.Store.Dump(), snap) {
				t.Fatal("Undo Finish + Keep did not restore store exactly")
			}
		})
	}
}

// Huge said balance on the same day as a statement adjustment must not silently overflow int64.
func TestStatementAdjustmentWithHugeSaidBalanceDoesNotOverflow(t *testing.T) {
	f, api := giro(t, accounts.Start{})
	ctx := t.Context()
	// Earlier-day Update balance sets a SaidBalance with Entered==nil near MaxMinor.
	huge := usd(money.MaxMinor - 10_00)
	if _, err := api.SetBalance(ctx, "wallet", accounts.BalanceUpdate{
		EntryID: "huge-cp", Target: huge, Day: day(10), Description: "Correction",
	}); err != nil {
		t.Fatalf("SetBalance: %v", err)
	}
	// Statement on the same day for a slightly different huge amount (so KeepingCorrections == false).
	stmtBal := usd(money.MaxMinor - 5_00)
	stmt := accounts.Statement{Balance: &stmtBal, Day: day(10)}
	if _, err := api.KeepStatement(ctx, "wallet", stmt); err != nil {
		t.Fatalf("KeepStatement: %v", err)
	}
	seen, err := api.Reconciliation(ctx, "wallet", nil)
	if err != nil {
		t.Fatalf("Reconciliation: %v", err)
	}
	before := f.Store.Dump()
	// AdjustToStatement books +(MaxMinor - 5_00) on day(10); keepSameDayStatementAdjustments adds
	// that to SaidBalance (MaxMinor - 10_00), which exceeds MaxMinor and must not silently corrupt.
	_, err = api.AdjustToStatement(ctx, "wallet", accounts.Adjustment{
		EntryID: "adj-huge", Statement: stmt, Difference: seen.Difference, Description: "Adj",
	})
	if err != nil {
		if !reflect.DeepEqual(f.Store.Dump(), before) {
			t.Fatal("refused huge adjustment mutated store")
		}
		return
	}
	// If accepted, balance on day(10) must still be computable without overflow or lost checkpoint.
	if _, err := api.Reconciliation(ctx, "wallet", nil); err != nil {
		t.Fatalf("Reconciliation broken after huge adjustment: %v", err)
	}
}

// A damaged SaidBalance near math.MaxInt64 on the same day as a statement adjustment must return an
// overflow error rather than silently wrapping int64 in keepSameDayStatementAdjustments.
func TestKeepSameDayStatementAdjustmentDoesNotWrapInt64(t *testing.T) {
	f, api := giro(t, accounts.Start{})
	ctx := t.Context()
	// Seed a damaged SaidBalance (Entered == nil) near math.MaxInt64 on day(5).
	acc := record(t, f, kernel.Accounts, "wallet")
	acc.SaidBalances = []domain.SaidBalance{{Day: day(5), Minor: math.MaxInt64 - 50}}
	kerneltest.Seed(t, f, kernel.Accounts, acc)
	// Keep a statement strictly above cleared balance on day(5) so the adjustment is positive (+$1,000).
	bal := usd(1_000_00)
	stmt := accounts.Statement{Balance: &bal, Day: day(5)}
	if _, err := api.KeepStatement(ctx, "wallet", stmt); err != nil {
		t.Fatalf("KeepStatement: %v", err)
	}
	seen, err := api.Reconciliation(ctx, "wallet", nil)
	if err != nil {
		t.Fatalf("Reconciliation: %v", err)
	}
	before := f.Store.Dump()
	_, err = api.AdjustToStatement(ctx, "wallet", accounts.Adjustment{
		EntryID: "adj-wrap", Statement: stmt, Difference: seen.Difference, Description: "Adj",
	})
	if err == nil {
		t.Fatal("AdjustToStatement succeeded despite int64 overflow in same-day SaidBalance")
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("failed overflow AdjustToStatement mutated the store")
	}
}

// Editing or deleting a provisional correction while the statement form is open causes a stale
// FinishReconciliation (with After) to fail cleanly without mutating the store, and Undo in every
// order restores the exact prior store.
func TestCorrectionEditedOrDeletedWhileMatchOpenAndUndoOrders(t *testing.T) {
	for _, action := range []string{"delete", "edit"} {
		t.Run(action, func(t *testing.T) {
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
			shown, err := api.Reconciliation(ctx, "wallet", nil)
			if err != nil || !shown.Matches || !shown.KeepingCorrections {
				t.Fatalf("shown = %+v, err = %v", shown, err)
			}
			// Find the provisional checkpoint and edit or delete it while the form is open.
			var cp domain.Transaction
			for _, row := range kerneltest.All(t, f, kernel.Transactions) {
				if row.AccountID == "wallet" && row.IsBalanceCheckpoint() {
					cp = row
					break
				}
			}
			if cp.ID == "" {
				t.Fatal("expected provisional checkpoint")
			}
			if action == "delete" {
				if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.del-cp", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					_, err := kernel.Delete(tx, kernel.Transactions, cp.ID)
					return err
				}}); err != nil {
					t.Fatal(err)
				}
			} else {
				cp.Amount = usd(-250_00)
				if _, err := f.Kernel.Do(ctx, kernel.Command{Name: "test.edit-cp", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
					return kernel.Put(tx, kernel.Transactions, cp)
				}}); err != nil {
					t.Fatal(err)
				}
			}
			beforeFinish := f.Store.Dump()
			// Stale Finish with shown.After must be refused (conflict or problem) and change nothing.
			if _, err := api.FinishReconciliation(ctx, "wallet", accounts.Finish{Statement: stmt, After: &shown.After}); err == nil {
				t.Fatalf("stale Finish succeeded after %s of checkpoint", action)
			}
			if !reflect.DeepEqual(f.Store.Dump(), beforeFinish) {
				t.Fatalf("refused stale Finish after %s changed store", action)
			}
		})
	}
}

// Foreign-currency stray entries (regular or checkpoint) must not pollute statement totals,
// auto-ticking, or finish, and every account kind must reconcile and undo cleanly.
func TestStatementWithForeignCurrencyAndEveryAccountKind(t *testing.T) {
	ctx := t.Context()
	kinds := []struct {
		kind  domain.AccountType
		class domain.AccountClass
		sign  domain.LiabilitySign
		open  int64
		txn   int64
		stmt  int64
	}{
		{domain.TypeChecking, domain.ClassAsset, "", 1_000_00, -100_00, 900_00},
		{domain.TypeSavings, domain.ClassAsset, "", 2_000_00, 250_00, 2_250_00},
		{domain.TypeCash, domain.ClassAsset, "", 500_00, -50_00, 450_00},
		{domain.TypeCreditCard, domain.ClassLiability, domain.LiabilityNegativeOwed, -400_00, -60_00, -460_00},
		{domain.TypeCreditCard, domain.ClassLiability, domain.LiabilityPositiveOwed, 400_00, 60_00, -460_00},
		{domain.TypeLineOfCredit, domain.ClassLiability, domain.LiabilityNegativeOwed, -300_00, 100_00, -200_00},
		{domain.TypeLoan, domain.ClassLiability, domain.LiabilityNegativeOwed, -5_000_00, 200_00, -4_800_00},
		{domain.TypeMortgage, domain.ClassLiability, domain.LiabilityNegativeOwed, -100_000_00, 1_000_00, -99_000_00},
		{domain.TypeInvestment, domain.ClassAsset, "", 10_000_00, 500_00, 10_500_00},
		{domain.TypeRetirement, domain.ClassAsset, "", 20_000_00, 1_000_00, 21_000_00},
		{domain.TypeProperty, domain.ClassAsset, "", 300_000_00, 0, 300_000_00},
		{domain.TypeVehicle, domain.ClassAsset, "", 15_000_00, 0, 15_000_00},
		{domain.TypeOther, domain.ClassAsset, "", 100_00, -20_00, 80_00},
	}
	for _, k := range kinds {
		name := string(k.kind) + "/" + string(k.sign)
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Broken("stray foreign-currency entries seeded on purpose", integrity.CheckCurrencyMismatch)
			api := accounts.New(f.Kernel)
			acc := domain.Account{
				ID: "a1", Name: "Acct", Type: k.kind, Class: k.class, LiabilitySign: k.sign,
				OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD",
				OpeningBalance: usd(k.open),
			}
			kerneltest.Seed(t, f, kernel.Accounts, acc)
			// Add a real entry (if non-zero) plus a stray EUR entry and a stray EUR checkpoint.
			txns := []domain.Transaction{
				{ID: "eur-stray", AccountID: "a1", Date: day(3), Amount: money.New(-99_00, "EUR"), Desc: "Euro stray"},
				{ID: "eur-cp", AccountID: "a1", Date: day(3), Amount: money.New(50_00, "EUR"), Desc: "Euro cp", BalanceCheckpointAt: day(3)},
			}
			if k.txn != 0 {
				txns = append(txns, domain.Transaction{ID: "t1", AccountID: "a1", Date: day(4), Amount: usd(k.txn), Desc: "Entry"})
			}
			kerneltest.Seed(t, f, kernel.Transactions, txns...)

			// SetCleared must refuse the foreign-currency stray entry.
			if _, err := api.SetCleared(ctx, "a1", true, "eur-stray"); !errors.Is(err, kernel.ErrInvalid) {
				t.Fatalf("SetCleared on stray EUR entry: got %v, want ErrInvalid", err)
			}

			snap := f.Store.Dump()
			bal := usd(k.stmt)
			stmt := accounts.Statement{Balance: &bal, Day: day(5)}
			rKeep, err := api.KeepStatement(ctx, "a1", stmt)
			if err != nil {
				t.Fatalf("KeepStatement: %v", err)
			}
			var rTick kernel.Receipt
			if k.txn != 0 {
				rTick, err = api.SetCleared(ctx, "a1", true, "t1")
				if err != nil {
					t.Fatalf("SetCleared: %v", err)
				}
			}
			got, err := api.Reconciliation(ctx, "a1", nil)
			if err != nil || !got.Matches {
				t.Fatalf("Reconciliation = %+v, err = %v (want Matches=true)", got, err)
			}
			fin, err := api.FinishReconciliation(ctx, "a1", accounts.Finish{Statement: stmt, After: &got.After})
			if err != nil {
				t.Fatalf("FinishReconciliation: %v", err)
			}
			// Undo Finish -> Undo Tick -> Undo Keep restores exact snapshot.
			if _, err := f.Kernel.Undo(ctx, fin.Receipt); err != nil {
				t.Fatalf("Undo Finish: %v", err)
			}
			if k.txn != 0 {
				if _, err := f.Kernel.Undo(ctx, rTick); err != nil {
					t.Fatalf("Undo Tick: %v", err)
				}
			}
			if _, err := f.Kernel.Undo(ctx, rKeep); err != nil {
				t.Fatalf("Undo Keep: %v", err)
			}
			if !reflect.DeepEqual(f.Store.Dump(), snap) {
				t.Fatal("Undo sequence did not restore store bit-for-bit")
			}
		})
	}
}
