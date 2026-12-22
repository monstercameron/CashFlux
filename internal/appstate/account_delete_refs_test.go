// SPDX-License-Identifier: MIT

package appstate

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func storedAccount(app *App, id string) domain.Account {
	ac, _ := app.findAccount(id)
	return ac
}

func refsAccount(id string) domain.Account {
	return domain.Account{ID: id, Name: id, Currency: "USD", Type: domain.TypeChecking, Class: domain.ClassAsset,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
}

func TestPutAccountWritesTheBalanceSnapshotWithTheAccount(t *testing.T) {
	at := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	app := newTestAppAt(t, at)
	ac := refsAccount("acc")
	ac.OpeningBalance = money.New(5000, "USD")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	snaps := app.BalanceHistory("acc")
	if len(snaps) != 1 || snaps[0].BalanceMinor != 5000 || !snaps[0].AsOf.Equal(at) || snaps[0].Currency != "USD" {
		t.Fatalf("snapshots after create = %+v, want one 5000 USD point at the app clock", snaps)
	}
	if got := storedAccount(app, "acc"); got.OpeningBalance.Amount != 5000 {
		t.Fatalf("stored opening balance = %d, want 5000", got.OpeningBalance.Amount)
	}
	ac.Name = "Renamed"
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	if n := len(app.BalanceHistory("acc")); n != 1 {
		t.Fatalf("%d snapshots after an edit that kept the balance, want 1", n)
	}
	ac.OpeningBalance = money.New(7000, "USD")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	if n := len(app.BalanceHistory("acc")); n != 2 {
		t.Fatalf("%d snapshots after a balance change, want 2", n)
	}
}

func TestPutAccountRejectedWriteLeavesNoPhantomSnapshot(t *testing.T) {
	app := newApp(t, false)
	card := domain.Account{ID: "card", Name: "Card", Currency: "USD", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(9000, "USD"), LiabilitySign: "sideways"}
	if err := app.PutAccount(card); err == nil {
		t.Fatal("an account with an unknown liability sign was saved")
	}
	if snaps := app.BalanceHistory("card"); len(snaps) != 0 {
		t.Fatalf("snapshots = %+v, want none for an account that failed to save", snaps)
	}
	if _, ok, _ := app.Store().GetAccount("card"); ok {
		t.Fatal("the rejected account was stored")
	}
}

func TestPutAccountKeepsTheLiabilitySignWhenTheOpeningBalanceChanges(t *testing.T) {
	app := newApp(t, false)
	card := domain.Account{ID: "card", Name: "Card", Currency: "USD", Type: domain.TypeCreditCard, Class: domain.ClassLiability,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(9000, "USD")}
	if err := app.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	if got := storedAccount(app, "card").LiabilitySign; got != domain.LiabilityPositiveOwed {
		t.Fatalf("sign after create = %q, want positive_owed", got)
	}
	card.LiabilitySign = ""
	card.OpeningBalance = money.New(-4000, "USD")
	if err := app.PutAccount(card); err != nil {
		t.Fatal(err)
	}
	if got := storedAccount(app, "card").LiabilitySign; got != domain.LiabilityPositiveOwed {
		t.Fatalf("sign after a corrected opening balance = %q, want it kept as positive_owed", got)
	}
}

func TestPutAccountRefusesACurrencyChangeOnceTransactionsExist(t *testing.T) {
	app := newApp(t, false)
	ac := refsAccount("acc")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	ac.Currency = "EUR"
	if err := app.PutAccount(ac); err != nil {
		t.Fatalf("changing the currency of an empty account = %v, want it allowed", err)
	}
	ac.Currency = "USD"
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{ID: "t1", AccountID: "acc", Desc: "x", Amount: money.New(100, "USD"), Date: time.Now()}); err != nil {
		t.Fatal(err)
	}
	ac.Currency = "EUR"
	if err := app.PutAccount(ac); !errors.Is(err, ErrAccountCurrencyLocked) {
		t.Fatalf("PutAccount currency change = %v, want ErrAccountCurrencyLocked", err)
	}
	if got := storedAccount(app, "acc").Currency; got != "USD" {
		t.Fatalf("stored currency = %q, want USD", got)
	}
}

func TestSetDefaultMemberResolvesTheTargetBeforeWriting(t *testing.T) {
	app := newApp(t, false)
	for _, m := range []domain.Member{{ID: "m1", Name: "A", IsDefault: true}, {ID: "m2", Name: "B"}} {
		if err := app.Store().PutMember(m); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.SetDefaultMember("ghost"); err == nil {
		t.Fatal("SetDefaultMember with an unknown id succeeded")
	}
	if got := app.DefaultMemberID(); got != "m1" {
		t.Fatalf("default after a failed change = %q, want m1 kept", got)
	}
	if err := app.SetDefaultMember("m2"); err != nil {
		t.Fatal(err)
	}
	defaults := 0
	for _, m := range app.Members() {
		if m.IsDefault {
			defaults++
			if m.ID != "m2" {
				t.Fatalf("default member = %q, want m2", m.ID)
			}
		}
	}
	if defaults != 1 {
		t.Fatalf("%d default members, want exactly one", defaults)
	}
	asViewer(app)
	if err := app.SetDefaultMember("m1"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("viewer SetDefaultMember = %v, want ErrReadOnly", err)
	}
	if got := app.DefaultMemberID(); got != "m2" {
		t.Fatalf("default after a refused change = %q, want m2", got)
	}
}

func TestBulkMutateRestoresSuppressionAfterAPanic(t *testing.T) {
	app := newApp(t, false)
	fired := 0
	app.OnTxnMutated(func() { fired++ })
	func() {
		defer func() { _ = recover() }()
		app.BulkMutate(func() { panic("boom") })
	}()
	if app.triggersSuspended || app.suppressTxnObservers {
		t.Fatal("a panic inside BulkMutate left triggers or observers suppressed")
	}
	if fired != 0 {
		t.Fatalf("observers fired %d times for a panicked bulk edit, want 0", fired)
	}
	app.BulkMutate(func() {})
	if fired != 1 {
		t.Fatalf("observers fired %d times after a normal bulk edit, want 1", fired)
	}
}

func TestRecordReconciliationChangesNothingWhenTheAccountCannotBeSaved(t *testing.T) {
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	app := newApp(t, false)
	if err := app.PutAccount(acctCovAsset("chk", "Checking", 100000, at)); err != nil {
		t.Fatal(err)
	}
	acctCovCheckpoint(t, app, "cp1", "chk", 5000, at)
	// An account an older build left unnamed cannot be saved through validation.
	broken := storedAccount(app, "chk")
	broken.Name = ""
	if err := app.Store().PutAccount(broken); err != nil {
		t.Skipf("store refuses an unnamed account: %v", err)
	}
	if _, err := app.RecordReconciliation("chk", domain.Reconciliation{At: at.AddDate(0, 0, 1), StatementBalance: money.New(105000, "USD")}); err == nil {
		t.Fatal("RecordReconciliation succeeded for an account that does not validate")
	}
	if _, ok, _ := app.Store().GetTransaction("cp1"); !ok {
		t.Fatal("the checkpoint was retired although the reconciliation was not recorded")
	}
	if got := storedAccount(app, "chk"); len(got.Reconciliations) != 0 {
		t.Fatalf("reconciliations = %+v, want none", got.Reconciliations)
	}
}

func TestWithoutTriggersRestoresThePauseAfterAPanicAndIgnoresANilFunc(t *testing.T) {
	app := newApp(t, false)
	func() {
		defer func() { _ = recover() }()
		app.WithoutTriggers(func() { panic("boom") })
	}()
	if app.triggersSuspended {
		t.Fatal("a panic inside WithoutTriggers left workflow triggers paused")
	}
	app.WithoutTriggers(nil)
	app.BulkMutate(nil)
	if app.triggersSuspended || app.suppressTxnObservers {
		t.Fatal("a nil func changed the suppression state")
	}
}

func TestPutAccountRefusesACurrencyChangeWhileRecordsReferenceIt(t *testing.T) {
	seed := map[string]func(*testing.T, *App){
		"holding": func(t *testing.T, app *App) {
			if err := app.Store().PutHolding(domain.Holding{ID: "h", AccountID: "acc"}); err != nil {
				t.Fatal(err)
			}
		},
		"recurring entry": func(t *testing.T, app *App) {
			if err := app.Store().PutRecurring(domain.Recurring{ID: "rec", Label: "Rent", AccountID: "acc"}); err != nil {
				t.Fatal(err)
			}
		},
		"goal allocation": func(t *testing.T, app *App) {
			if err := app.Store().PutGoal(domain.Goal{ID: "g", Name: "Trip", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
				TargetAmount: money.New(1000, "USD"),
				Allocations:  []domain.GoalAllocation{{AccountID: "acc", Amount: money.New(10, "USD")}}}); err != nil {
				t.Fatal(err)
			}
		},
		"earmark": func(t *testing.T, app *App) {
			if err := app.Store().PutEarmark(domain.Earmark{ID: "em", DestinationID: "acc", DestinationKind: domain.EarmarkKindAccount,
				Amount: money.New(500, "USD"), Currency: "USD"}); err != nil {
				t.Fatal(err)
			}
		},
		"realized sale": func(t *testing.T, app *App) {
			if err := app.Store().PutRealizedSale(domain.RealizedSale{ID: "rs", AccountID: "acc", Name: "Fund"}); err != nil {
				t.Fatal(err)
			}
		},
		"debt payment link": func(t *testing.T, app *App) {
			if err := app.Store().PutDebtPaymentLink(domain.DebtPaymentLink{ID: "link", DebtAccountID: "acc", Currency: "USD"}); err != nil {
				t.Fatal(err)
			}
		},
		"sweep rule source": func(t *testing.T, app *App) {
			if err := app.Store().PutSweepRule(domain.SweepRule{ID: "sw", SourceAccountID: "acc", DestAccountID: "elsewhere", Cadence: domain.SweepMonthly}); err != nil {
				t.Fatal(err)
			}
		},
		"sweep rule destination": func(t *testing.T, app *App) {
			if err := app.Store().PutSweepRule(domain.SweepRule{ID: "sw", SourceAccountID: "elsewhere", DestAccountID: "acc", Cadence: domain.SweepMonthly}); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, add := range seed {
		t.Run(name, func(t *testing.T) {
			app := newApp(t, false)
			ac := refsAccount("acc")
			if err := app.PutAccount(ac); err != nil {
				t.Fatal(err)
			}
			add(t, app)
			st := app.Store()
			// The records and the account's own history as they stand before the refused change.
			counts := func() [5]int {
				earmarks, _ := st.ListEarmarks()
				sales, _ := st.ListRealizedSales()
				links, _ := st.ListDebtPaymentLinks()
				sweeps, _ := st.ListSweepRules()
				snaps, _ := st.ListBalanceSnapshots("acc")
				return [5]int{len(earmarks), len(sales), len(links), len(sweeps), len(snaps)}
			}
			before := counts()
			ac.Currency = "EUR"
			if err := app.PutAccount(ac); !errors.Is(err, ErrAccountCurrencyLocked) {
				t.Fatalf("PutAccount currency change = %v, want ErrAccountCurrencyLocked", err)
			}
			if got := storedAccount(app, "acc").Currency; got != "USD" {
				t.Fatalf("stored currency = %q, want USD", got)
			}
			if after := counts(); after != before {
				t.Fatalf("record counts (earmarks, sales, links, sweeps, snapshots) = %v after the refusal, want %v", after, before)
			}
			snaps, _ := st.ListBalanceSnapshots("acc")
			for _, sn := range snaps {
				if sn.Currency == "EUR" {
					t.Fatalf("snapshot %s was re-stamped to %q by a refused change", sn.ID, sn.Currency)
				}
			}
		})
	}

	t.Run("records on another account do not lock it", func(t *testing.T) {
		app := newApp(t, false)
		for _, id := range []string{"acc", "other"} {
			if err := app.PutAccount(refsAccount(id)); err != nil {
				t.Fatal(err)
			}
		}
		if err := app.Store().PutHolding(domain.Holding{ID: "h", AccountID: "other"}); err != nil {
			t.Fatal(err)
		}
		ac := refsAccount("acc")
		ac.Currency = "EUR"
		if err := app.PutAccount(ac); err != nil {
			t.Fatalf("PutAccount currency change = %v, want it allowed", err)
		}
	})
}

func TestPutAccountMovesALoneOpeningSnapshotWithACurrencyCorrection(t *testing.T) {
	app := newApp(t, false)
	ac := refsAccount("acc")
	ac.OpeningBalance = money.New(1000, "USD")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	ac.Currency = "EUR"
	ac.OpeningBalance = money.New(1000, "EUR")
	if err := app.PutAccount(ac); err != nil {
		t.Fatalf("correcting the currency of a just-created account = %v, want it allowed", err)
	}
	if got := storedAccount(app, "acc").Currency; got != "EUR" {
		t.Fatalf("stored currency = %q, want EUR", got)
	}
	snaps := app.BalanceHistory("acc")
	if len(snaps) != 1 || snaps[0].Currency != "EUR" || snaps[0].BalanceMinor != 1000 {
		t.Fatalf("balance history = %+v, want the one opening point restated in EUR", snaps)
	}
}

func TestPutAccountCurrencyChangeRestampsEveryOpeningBalanceSnapshot(t *testing.T) {
	app := newApp(t, false)
	ac := refsAccount("acc")
	ac.OpeningBalance = money.New(1000, "USD")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	ac.OpeningBalance = money.New(2500, "USD")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	ac.OpeningBalance = money.New(2600, "USD")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	if n := len(app.BalanceHistory("acc")); n < 2 {
		t.Fatalf("%d balance snapshots after balance edits, want at least two", n)
	}
	other := refsAccount("other")
	other.OpeningBalance = money.New(700, "USD")
	if err := app.PutAccount(other); err != nil {
		t.Fatal(err)
	}

	ac.Currency = "EUR"
	ac.OpeningBalance = money.New(2600, "EUR")
	if err := app.PutAccount(ac); err != nil {
		t.Fatalf("currency change on an account with only opening-balance snapshots = %v, want it allowed", err)
	}
	if got := storedAccount(app, "acc").Currency; got != "EUR" {
		t.Fatalf("stored currency = %q, want EUR", got)
	}
	for _, s := range app.BalanceHistory("acc") {
		if s.Currency != "EUR" {
			t.Fatalf("snapshot %+v kept the old currency, want EUR", s)
		}
	}
	for _, s := range app.BalanceHistory("other") {
		if s.Currency != "USD" {
			t.Fatalf("another account's snapshot %+v changed currency", s)
		}
	}
}

func TestPutAccountCurrencyChangeWithABalanceEditAddsOnePointInTheNewCurrency(t *testing.T) {
	app := newApp(t, false)
	ac := refsAccount("acc")
	ac.OpeningBalance = money.New(1000, "USD")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	ac.Currency = "EUR"
	ac.OpeningBalance = money.New(1200, "EUR")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	snaps := app.BalanceHistory("acc")
	if len(snaps) != 2 {
		t.Fatalf("balance history = %+v, want the earlier point and the corrected one", snaps)
	}
	for _, s := range snaps {
		if s.Currency != "EUR" {
			t.Fatalf("snapshot %+v is not in EUR", s)
		}
	}
}

func TestPutAccountCurrencyChangeStaysRefusedWithATransactionAndSnapshots(t *testing.T) {
	app := newApp(t, false)
	ac := refsAccount("acc")
	ac.OpeningBalance = money.New(1000, "USD")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	ac.OpeningBalance = money.New(2500, "USD")
	if err := app.PutAccount(ac); err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{ID: "t1", AccountID: "acc", Desc: "x", Amount: money.New(100, "USD"), Date: time.Now()}); err != nil {
		t.Fatal(err)
	}
	ac.Currency = "EUR"
	ac.OpeningBalance = money.New(2500, "EUR")
	if err := app.PutAccount(ac); !errors.Is(err, ErrAccountCurrencyLocked) {
		t.Fatalf("PutAccount currency change = %v, want ErrAccountCurrencyLocked", err)
	}
	for _, s := range app.BalanceHistory("acc") {
		if s.Currency != "USD" {
			t.Fatalf("a refused change re-stamped snapshot %+v", s)
		}
	}
}
