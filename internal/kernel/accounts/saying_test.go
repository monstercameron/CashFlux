// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/provisional"
)

// said is a household in which somebody said that 80.00 were in the account "spare" on the 5th, 20.00 less than
// its books had. It returns the correction that was booked for it.
func said(t *testing.T) (*kerneltest.Fixture, accounts.API, domain.Transaction) {
	t.Helper()
	f, api := household(t, ruled)
	if _, err := api.SetBalance(t.Context(), "spare", accounts.BalanceUpdate{EntryID: "said", Target: usd(80_00), Day: day(5)}); err != nil {
		t.Fatal(err)
	}
	return f, api, correction(t, f)
}

// correction is the only one of the account "spare".
func correction(t *testing.T, f *kerneltest.Fixture) domain.Transaction {
	t.Helper()
	rows := corrections(t, f)
	if len(rows) != 1 {
		t.Fatalf("%d corrections, want one: %+v", len(rows), rows)
	}
	return rows[0]
}

func corrections(t *testing.T, f *kerneltest.Fixture) []domain.Transaction {
	t.Helper()
	rows, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
	if err != nil {
		t.Fatal(err)
	}
	return provisional.Of(domain.Account{ID: "spare", Currency: "USD"}, rows)
}

// saidOn is what the account "spare" remembers of a day.
func saidOn(t *testing.T, f *kerneltest.Fixture, on int) (int64, bool) {
	t.Helper()
	s, there := provisional.On(record(t, f, kernel.Accounts, "spare").SaidBalances, day(on))
	return s.Minor, there
}

// spent is a payment of 5.00 that arrives late, for a day before the balance was said.
var spent = domain.Transaction{ID: "late", AccountID: "spare", Date: day(3), Payee: "Shop", Amount: usd(-5_00)}

func balanceIs(t *testing.T, api accounts.API, want int64) {
	t.Helper()
	if got, err := api.Balance(t.Context(), "spare"); err != nil || got.Now != usd(want) {
		t.Errorf("the account holds %v, want %v: %v", got.Now, usd(want), err)
	}
}

// Who changes the amount of a correction in the list of transactions says another balance for its day.
func TestAnotherAmountOfACorrectionIsAnotherBalance(t *testing.T) {
	f, api, row := said(t)
	row.Amount = usd(-30_00)
	changed := writes(t, f, kernel.Transactions, row, true)
	if minor, there := saidOn(t, f, 5); !there || minor != 70_00 {
		t.Errorf("the account remembers %d, %v, want 7000", minor, there)
	}
	writes(t, f, kernel.Transactions, spent, true)
	balanceIs(t, api, 70_00)
	if got := correction(t, f).Amount; got != usd(-25_00) {
		t.Errorf("the correction is %v, want what the payment leaves of it", got)
	}
	if err := back(t, f, changed.EntryID); err != nil {
		t.Fatal(err)
	}
	balanceIs(t, api, 80_00)
}

// Who moves a correction to another day says the balance for that day, and none any more for the first.
func TestACorrectionOnAnotherDaySaysTheBalanceOfThatDay(t *testing.T) {
	f, api, row := said(t)
	row.Date = day(8)
	writes(t, f, kernel.Transactions, row, true)
	if _, there := saidOn(t, f, 5); there {
		t.Error("the account still remembers the first day")
	}
	if minor, there := saidOn(t, f, 8); !there || minor != 80_00 {
		t.Errorf("the account remembers %d, %v of the new day, want 8000", minor, there)
	}
	late := spent
	late.Date = day(7) // after the first day: only the new one takes it in
	writes(t, f, kernel.Transactions, late, true)
	balanceIs(t, api, 80_00)
}

// Who deletes a correction says nothing about its day any more, so that a payment that arrives late counts.
func TestWithoutItsCorrectionNothingIsSaid(t *testing.T) {
	f, api, row := said(t)
	gone := writes(t, f, kernel.Transactions, row, false)
	if _, there := saidOn(t, f, 5); there {
		t.Error("the account still remembers the balance")
	}
	balanceIs(t, api, 100_00)
	if err := back(t, f, gone.EntryID); err != nil {
		t.Fatal(err)
	}
	if minor, there := saidOn(t, f, 5); !there || minor != 80_00 {
		t.Errorf("after Undo the account remembers %d, %v", minor, there)
	}
	balanceIs(t, api, 80_00)

	writes(t, f, kernel.Transactions, row, false)
	writes(t, f, kernel.Transactions, spent, true)
	balanceIs(t, api, 95_00)
	if rows := corrections(t, f); len(rows) != 0 {
		t.Errorf("a correction came back: %+v", rows)
	}
}

// An account that becomes a debt reads its amounts the other way round. The balance that was said goes with it, and
// no correction appears for a difference that nobody told of.
func TestASaidBalanceTurnsWithItsAccount(t *testing.T) {
	f, api := household(t, ruled)
	if _, err := api.SetBalance(t.Context(), "spare", accounts.BalanceUpdate{EntryID: "said", Target: usd(100_00), Day: day(5)}); err != nil {
		t.Fatal(err)
	}
	if rows := corrections(t, f); len(rows) != 0 {
		t.Fatalf("set-up: the balance was right, and %+v was booked", rows)
	}
	turn := edit(t, api, "spare")
	turn.Type = domain.TypeCreditCard
	if _, err := api.Edit(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	now, err := api.Balance(t.Context(), "spare")
	if err != nil {
		t.Fatal(err)
	}
	if rows := corrections(t, f); len(rows) != 0 {
		t.Errorf("a correction was booked: %+v", rows)
	}
	writes(t, f, kernel.Transactions, spent, true)
	if after, err := api.Balance(t.Context(), "spare"); err != nil || after.Now != now.Now {
		t.Errorf("a late payment changes the balance that was said from %v to %v: %v", now.Now, after.Now, err)
	}
}

// A correction can be put into a category of its kind, by itself and together with other changes of the account.
func TestACorrectionGoesOnlyIntoACategoryOfItsKind(t *testing.T) {
	f, api := household(t, ruled)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}, domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome})
	for _, test := range []struct {
		category string
		right    func(error) bool
	}{
		{"pay", func(err error) bool { return slices.Equal(problems(t, err), []string{accounts.ProblemUnusable}) }},
		{"gone", func(err error) bool { return errors.Is(err, kernel.ErrNotFound) }},
		{"food", func(err error) bool { return err == nil }},
	} {
		update := accounts.BalanceUpdate{EntryID: "said", Target: usd(80_00), Day: day(5), CategoryID: test.category}
		if _, err := api.SetBalance(t.Context(), "spare", update); !test.right(err) {
			t.Errorf("%s: %v", test.category, err)
		}
		change := edit(t, api, "savings")
		change.Name, change.Balance = "Rainy days", &update
		change.Balance.EntryID = "with"
		if _, err := api.Edit(t.Context(), change); !test.right(err) {
			t.Errorf("%s, with another name: %v", test.category, err)
		}
	}
	if got := correction(t, f).CategoryID; got != "food" {
		t.Errorf("the correction is in %q", got)
	}
}

// Somebody changed a file by hand, or the storage of a device was damaged: the account takes entries as before.
func TestADamagedListOfBalancesDoesNotCloseAnAccount(t *testing.T) {
	at := func(on int, minor int64) domain.SaidBalance { return domain.SaidBalance{Day: day(on), Minor: minor} }
	for name, list := range map[string][]domain.SaidBalance{
		"in another order":   {at(8, 90_00), at(5, 80_00)},
		"a day twice":        {at(5, 80_00), at(5, 70_00), at(8, 90_00)},
		"a day of no year":   {{Minor: 5}, at(5, 80_00), at(8, 90_00)},
		"a day of year 9999": {at(5, 80_00), at(8, 90_00), {Day: time.Date(9999, 1, 2, 0, 0, 0, 0, time.UTC), Minor: 5}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t, ruled)
			account := record(t, f, kernel.Accounts, "spare")
			account.SaidBalances = list
			kerneltest.Seed(t, f, kernel.Accounts, account)
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.pay", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Transactions, spent)
			}}); err != nil {
				t.Fatalf("a payment is refused: %v", err)
			}
			balanceIs(t, api, 90_00)
			if got, err := api.PreviewBalance(t.Context(), "spare", accounts.BalanceUpdate{Target: usd(1), Day: day(5)}); err != nil || got.Now != usd(80_00) {
				t.Errorf("on the 5th it held %v, %v", got.Now, err)
			}
			if _, err := api.SetBalance(t.Context(), "spare", accounts.BalanceUpdate{EntryID: "now", Target: usd(60_00)}); err != nil {
				t.Errorf("a balance is refused: %v", err)
			}
			balanceIs(t, api, 60_00)
		})
	}
}
