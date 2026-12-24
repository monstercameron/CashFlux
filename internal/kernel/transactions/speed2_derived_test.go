// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func seedBasic(t *testing.T, f *kerneltest.Fixture, acctName, payee string, amt int64, withDup bool) {
	t.Helper()
	d := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{
		Name: "test.settings", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
		},
	}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: acctName, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
	)
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "chk", Date: d, Payee: payee, Desc: payee, CategoryID: "food", Amount: money.New(amt, "USD"), Source: domain.TxnSourceManual},
	}
	if withDup {
		txns = append(txns, domain.Transaction{
			ID: "t2", AccountID: "chk", Date: d, Payee: payee, Desc: payee, CategoryID: "food",
			Amount: money.New(amt, "USD"), Source: domain.TxnSourceImported, SourceDocID: "doc1",
		})
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
}

func concernCount(p transactions.Page, kind transactions.ConcernKind) int {
	for _, c := range p.Concerns {
		if c.Kind == kind {
			return c.Count
		}
	}
	return 0
}

func TestDerivedCacheSafeAcrossHouseholdChange(t *testing.T) {
	d := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	view := transactions.View{Time: transactions.Time{Kind: transactions.Month, From: d}}

	// Two separate households with identical record counts / version numbers.
	fA := kerneltest.New(t)
	seedBasic(t, fA, "Alpha Bank", "Alpha Cafe", -1200, true)
	apiA := transactions.New(fA.Kernel)

	fB := kerneltest.New(t)
	seedBasic(t, fB, "Beta Bank", "Beta Store", -5500, false)
	apiB := transactions.New(fB.Kernel)

	pA, err := apiA.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	pB, err := apiB.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	if concernCount(pA, transactions.ConcernTwice) != 1 || pA.Choices.Accounts[0].Name != "Alpha Bank" {
		t.Fatalf("household A unexpected: twice=%d acct=%v", concernCount(pA, transactions.ConcernTwice), pA.Choices.Accounts)
	}
	if concernCount(pB, transactions.ConcernTwice) != 0 || pB.Choices.Accounts[0].Name != "Beta Bank" {
		t.Fatalf("household B leaked A's cache: twice=%d acct=%v", concernCount(pB, transactions.ConcernTwice), pB.Choices.Accounts)
	}
}

func TestDerivedCacheSafeAcrossBackupRestoreAndActorChange(t *testing.T) {
	d := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	view := transactions.View{Time: transactions.Time{Kind: transactions.Month, From: d}}

	f := kerneltest.New(t)
	seedBasic(t, f, "Before Restore", "Old Cafe", -1200, true)
	api := transactions.New(f.Kernel)

	pBefore, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	if !pBefore.CanEdit || concernCount(pBefore, transactions.ConcernTwice) != 1 || pBefore.Choices.Accounts[0].Name != "Before Restore" {
		t.Fatalf("before restore unexpected: canEdit=%v twice=%d accts=%v", pBefore.CanEdit, concernCount(pBefore, transactions.ConcernTwice), pBefore.Choices.Accounts)
	}

	// Change the person looking at the exact same kernel version -> CanEdit flips immediately.
	f.Identity.Become(domain.RoleViewer)
	pViewer, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	if pViewer.CanEdit {
		t.Fatalf("viewer saw cached CanEdit=true")
	}
	f.Identity.Become(domain.RoleOwner)

	// Restore backup via a Whole command replacing accounts and transactions.
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{
		Name: "test.restore", Needs: kernel.EditRecords, Whole: true,
		Plan: func(tx *kernel.Tx) error {
			for _, id := range []string{"t1", "t2"} {
				if _, err := kernel.Delete(tx, kernel.Transactions, id); err != nil {
					return err
				}
			}
			if err := kernel.Put(tx, kernel.Accounts, domain.Account{
				ID: "chk2", Name: "Restored Bank", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
			}); err != nil {
				return err
			}
			if _, err := kernel.Delete(tx, kernel.Accounts, "chk"); err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{
				ID: "r1", AccountID: "chk2", Date: day, Payee: "New Shop", Desc: "New Shop", CategoryID: "food",
				Amount: money.New(-3300, "USD"), Source: domain.TxnSourceManual,
			})
		},
	}); err != nil {
		t.Fatal(err)
	}

	pAfter, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	if concernCount(pAfter, transactions.ConcernTwice) != 0 {
		t.Fatalf("stale ConcernTwice after backup restore: %v", pAfter.Concerns)
	}
	if len(pAfter.Choices.Accounts) != 1 || pAfter.Choices.Accounts[0].Name != "Restored Bank" {
		t.Fatalf("stale Choices after backup restore: %v", pAfter.Choices.Accounts)
	}

	// Unrelated write (Task) keeps cache valid; Values write (ApartName) invalidates twice.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "r2", AccountID: "chk2", Date: day, Payee: "New Shop", Desc: "New Shop", CategoryID: "food",
			Amount: money.New(-3300, "USD"), Source: domain.TxnSourceImported, SourceDocID: "doc2"},
	)
	pDup, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	if concernCount(pDup, transactions.ConcernTwice) != 1 {
		t.Fatalf("expected 1 duplicate concern after adding r2, got %v", pDup.Concerns)
	}
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{
		Name: "test.apart", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			for id, other := range map[string]string{"r1": "r2", "r2": "r1"} {
				txt, err := dedupe.ApartText([]string{other})
				if err != nil {
					return err
				}
				if err := kernel.SetValue(tx, kernel.Values, dedupe.ApartName(id), txt); err != nil {
					return err
				}
			}
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	pApart, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	if concernCount(pApart, transactions.ConcernTwice) != 0 {
		t.Fatalf("expected 0 duplicate concerns after marking apart, got %v", pApart.Concerns)
	}
	if slices.ContainsFunc(pApart.Groups, func(g transactions.Group) bool {
		return slices.ContainsFunc(g.Rows, func(r transactions.Row) bool { return r.Mark == transactions.MarkTwice })
	}) {
		t.Fatalf("row still marked MarkTwice after marking apart")
	}
}
