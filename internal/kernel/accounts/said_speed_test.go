// SPDX-License-Identifier: MIT

package accounts_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

func saidBalanceOn(day time.Time, minor int64) domain.SaidBalance {
	return domain.SaidBalance{Day: day, Minor: minor}
}

func balanceOf(t *testing.T, api accounts.API, id string) int64 {
	t.Helper()
	got, err := api.Balance(t.Context(), id)
	if err != nil {
		t.Fatalf("Balance(%s): %v", id, err)
	}
	return got.Now.Amount
}

// TestChangedBalancesEdgeCases checks that holdSaid / hearSaid keep said balances exact when an
// entry is moved between accounts, deleted, transferred, booked on a new account, moved off a
// deleted account, or changed in bulk across many accounts (as sync does).
func TestChangedBalancesEdgeCases(t *testing.T) {
	t.Run("entry moved between two accounts with said balances", func(t *testing.T) {
		f, api := household(t, ruled)
		d5, d10 := f.Today().AddDate(0, 0, -5), f.Today().AddDate(0, 0, -1)
		a := asset("a", "A", domain.TypeChecking)
		a.SaidBalances = []domain.SaidBalance{saidBalanceOn(d10, 100_00)}
		b := asset("b", "B", domain.TypeChecking)
		b.SaidBalances = []domain.SaidBalance{saidBalanceOn(d10, 200_00)}
		kerneltest.Seed(t, f, kernel.Accounts, a, b)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "e1", AccountID: "a", Date: d5, Amount: usd(30_00), Source: domain.TxnSourceImported},
		)
		// Force checkpoints to match initial said balances.
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.init", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "init", AccountID: "a", Date: d5, Amount: usd(0)})
		}}); err != nil {
			t.Fatal(err)
		}
		// Move e1 from a to b.
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.move", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			row, err := kernel.Require(tx, kernel.Transactions, "e1")
			if err != nil {
				return err
			}
			row.AccountID = "b"
			return kernel.Put(tx, kernel.Transactions, row)
		}}); err != nil {
			t.Fatal(err)
		}
		if got := balanceOf(t, api, "a"); got != 100_00 {
			t.Errorf("account a balance = %d, want 10000", got)
		}
		if got := balanceOf(t, api, "b"); got != 200_00 {
			t.Errorf("account b balance = %d, want 20000", got)
		}
	})

	t.Run("deleted entry on account with said balance", func(t *testing.T) {
		f, api := household(t, ruled)
		d5, d10 := f.Today().AddDate(0, 0, -5), f.Today().AddDate(0, 0, -1)
		a := asset("a", "A", domain.TypeChecking)
		a.SaidBalances = []domain.SaidBalance{saidBalanceOn(d10, 100_00)}
		kerneltest.Seed(t, f, kernel.Accounts, a)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "e1", AccountID: "a", Date: d5, Amount: usd(40_00), Source: domain.TxnSourceImported},
			domain.Transaction{ID: "e2", AccountID: "a", Date: d5, Amount: usd(10_00), Source: domain.TxnSourceImported},
		)
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.del", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Transactions, "e1")
			return err
		}}); err != nil {
			t.Fatal(err)
		}
		if got := balanceOf(t, api, "a"); got != 100_00 {
			t.Errorf("account a balance after delete = %d, want 10000", got)
		}
	})

	t.Run("transfer between two accounts with said balances", func(t *testing.T) {
		f, api := household(t, ruled)
		d5, d10 := f.Today().AddDate(0, 0, -5), f.Today().AddDate(0, 0, -1)
		a := asset("a", "A", domain.TypeChecking)
		a.SaidBalances = []domain.SaidBalance{saidBalanceOn(d10, 500_00)}
		b := asset("b", "B", domain.TypeSavings)
		b.SaidBalances = []domain.SaidBalance{saidBalanceOn(d10, 300_00)}
		kerneltest.Seed(t, f, kernel.Accounts, a, b)
		if _, err := api.Transfer(t.Context(), accounts.Transfer{ID: "tr", FromAccountID: "a", ToAccountID: "b", Amount: usd(100_00), Day: d5}); err != nil {
			t.Fatal(err)
		}
		if got := balanceOf(t, api, "a"); got != 500_00 {
			t.Errorf("account a balance after transfer = %d, want 50000", got)
		}
		if got := balanceOf(t, api, "b"); got != 300_00 {
			t.Errorf("account b balance after transfer = %d, want 30000", got)
		}
	})

	t.Run("new account and gone account", func(t *testing.T) {
		f, api := household(t, ruled)
		d5, d10 := f.Today().AddDate(0, 0, -5), f.Today().AddDate(0, 0, -1)
		newDraft := wallet()
		newDraft.ID, newDraft.Name, newDraft.Opening, newDraft.Start = "brand-new", "Brand New", money.Money{}, &accounts.Start{Amount: usd(75_00), Now: true}
		if _, err := api.Add(t.Context(), newDraft); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.newEntry", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{
				ID: "new-e1", AccountID: "brand-new", Date: d5, Amount: usd(25_00), Source: domain.TxnSourceImported,
			})
		}}); err != nil {
			t.Fatal(err)
		}
		if got := balanceOf(t, api, "brand-new"); got != 75_00 {
			t.Errorf("brand-new balance after imported entry = %d, want 7500", got)
		}
		a := asset("a", "A", domain.TypeChecking)
		a.SaidBalances = []domain.SaidBalance{saidBalanceOn(d10, 150_00)}
		kerneltest.Seed(t, f, kernel.Accounts, a)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "orphan-move", AccountID: "gone", Date: d5, Amount: usd(25_00), Source: domain.TxnSourceImported},
		)
		// Move entry from deleted account "gone" onto existing account "a".
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.moveGone", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			row, err := kernel.Require(tx, kernel.Transactions, "orphan-move")
			if err != nil {
				return err
			}
			row.AccountID = "a"
			return kernel.Put(tx, kernel.Transactions, row)
		}}); err != nil {
			t.Fatal(err)
		}
		if got := balanceOf(t, api, "a"); got != 150_00 {
			t.Errorf("account a balance after move from gone account = %d, want 15000", got)
		}
	})

	t.Run("bulk sync-like change across many accounts", func(t *testing.T) {
		f, api := household(t, ruled)
		d5, d10 := f.Today().AddDate(0, 0, -5), f.Today().AddDate(0, 0, -1)
		const nAccts = 40
		accts := make([]domain.Account, nAccts)
		for i := range nAccts {
			a := asset(fmt.Sprintf("s-%02d", i), fmt.Sprintf("Sync %02d", i), domain.TypeChecking)
			a.SaidBalances = []domain.SaidBalance{saidBalanceOn(d10, int64(100_00*(i+1)))}
			accts[i] = a
		}
		kerneltest.Seed(t, f, kernel.Accounts, accts...)
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.sync", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for i := range nAccts {
				id := fmt.Sprintf("s-%02d", i)
				if err := kernel.Put(tx, kernel.Transactions, domain.Transaction{
					ID: fmt.Sprintf("st-%02d", i), AccountID: id, Date: d5,
					Amount: usd(int64(10_00 * (i + 1))), Source: domain.TxnSourceImported,
				}); err != nil {
					return err
				}
			}
			return nil
		}}); err != nil {
			t.Fatal(err)
		}
		for i := range nAccts {
			id := fmt.Sprintf("s-%02d", i)
			want := int64(100_00 * (i + 1))
			if got := balanceOf(t, api, id); got != want {
				t.Errorf("%s balance = %d, want %d", id, got, want)
			}
		}
	})
}

func seedFiftyThousandForBench(b *testing.B) (*kerneltest.Fixture, int) {
	b.Helper()
	const numAccounts = 100
	const numTxns = 50_000
	f := kerneltest.New(&testing.T{}, ruled, func(c *kernel.Config) { c.VerifyReads = false })
	today := f.Today()
	d10 := today.AddDate(0, 0, -5)
	accts := make([]domain.Account, numAccounts)
	for i := range numAccounts {
		a := in("USD", asset(fmt.Sprintf("acct-%02d", i), fmt.Sprintf("Acct %02d", i), domain.TypeChecking), 1000_00)
		if i == 0 || i == 1 {
			a.SaidBalances = []domain.SaidBalance{{Day: d10, Minor: reconcile.Stated(1000_00, reconcile.ConventionFor(a))}}
		}
		accts[i] = a
	}
	kerneltest.Seed(&testing.T{}, f, kernel.Accounts, accts...)
	txns := make([]domain.Transaction, numTxns)
	for j := range numTxns {
		id := fmt.Sprintf("acct-%02d", j%numAccounts)
		txns[j] = domain.Transaction{
			ID: fmt.Sprintf("t%05d", j), AccountID: id, Date: today.AddDate(0, 0, -(j % 365)),
			Payee: "Shop", Desc: "Entry", Amount: usd(-100), Source: domain.TxnSourceManual, Cleared: true,
		}
	}
	kerneltest.Seed(&testing.T{}, f, kernel.Transactions, txns...)
	return f, numAccounts
}

func BenchmarkSaveSingleEntry50k(b *testing.B) {
	f, _ := seedFiftyThousandForBench(b)
	day := f.Today()
	ctx := b.Context()
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		id := fmt.Sprintf("bench-%d", i)
		if _, err := f.Do(ctx, kernel.Command{Name: "bench.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, domain.Transaction{
				ID: id, AccountID: "acct-00", Date: day, Payee: "Cafe", Desc: "Coffee",
				Amount: usd(-500), Source: domain.TxnSourceManual,
			})
		}}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSaveSyncMany50k(b *testing.B) {
	f, nAccts := seedFiftyThousandForBench(b)
	day := f.Today()
	ctx := b.Context()
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if _, err := f.Do(ctx, kernel.Command{Name: "bench.sync", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for a := range nAccts {
				id := fmt.Sprintf("bsync-%d-%d", i, a)
				if err := kernel.Put(tx, kernel.Transactions, domain.Transaction{
					ID: id, AccountID: fmt.Sprintf("acct-%02d", a), Date: day, Payee: "Sync", Desc: "Entry",
					Amount: usd(-100), Source: domain.TxnSourceManual,
				}); err != nil {
					return err
				}
			}
			return nil
		}}); err != nil {
			b.Fatal(err)
		}
	}
}
