// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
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

// A second tap, or an answer that got lost on the way, says the same balance again. The form still shows the balance
// from before the first.
func TestTheSameBalanceSaidTwiceIsNoConflict(t *testing.T) {
	f, api := household(t, ruled)
	shown := usd(100_00)
	update := accounts.BalanceUpdate{EntryID: "said", Target: usd(80_00), Day: day(5), Shown: &shown}
	if _, err := api.SetBalance(t.Context(), "spare", update); err != nil {
		t.Fatal(err)
	}
	before := f.Store.Dump()
	if _, err := api.SetBalance(t.Context(), "spare", update); err != nil {
		t.Errorf("the second time: %v", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("the second time changed something")
	}
	for name, change := range map[string]func(*accounts.BalanceUpdate){
		"another form":    func(u *accounts.BalanceUpdate) { u.EntryID = "other" },
		"another balance": func(u *accounts.BalanceUpdate) { u.Target = usd(70_00) },
	} {
		other := update
		change(&other)
		if _, err := api.SetBalance(t.Context(), "spare", other); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("%s with a balance that is not there any more: %v", name, err)
		}
	}
}

// Who says the balance of an earlier day knows the account since then. A day after the first one changes nothing.
func TestAnEarlierBalanceMovesTheFirstKnownDay(t *testing.T) {
	for _, test := range []struct{ said, want int }{{5, 5}, {12, 10}} {
		f, api := household(t, ruled)
		account := record(t, f, kernel.Accounts, "spare")
		account.KnownSince, account.BalanceAsOf = day(10), day(18)
		kerneltest.Seed(t, f, kernel.Accounts, account)
		if _, err := api.SetBalance(t.Context(), "spare", accounts.BalanceUpdate{EntryID: "said", Target: usd(80_00), Day: day(test.said)}); err != nil {
			t.Fatal(err)
		}
		got := record(t, f, kernel.Accounts, "spare")
		if !got.KnownFrom().Equal(day(test.want)) || !got.BalanceAsOf.Equal(day(18)) {
			t.Errorf("a balance of the %d.: known from %v and confirmed on %v", test.said, got.KnownFrom(), got.BalanceAsOf)
		}
	}
}

// A correction that is moved to another account in the list of transactions says a balance there, and none here.
func TestACorrectionInAnotherAccountSaysTheBalanceThere(t *testing.T) {
	f, api, row := said(t)
	row.AccountID = "savings"
	writes(t, f, kernel.Transactions, row, true)
	if _, there := saidOn(t, f, 5); there {
		t.Error("the first account still remembers the balance")
	}
	balanceIs(t, api, 100_00)
	if s, there := provisional.On(record(t, f, kernel.Accounts, "savings").SaidBalances, day(5)); !there || s.Minor != 80_00 {
		t.Errorf("the other account remembers %+v, %v", s, there)
	}
}

// A correction that only follows a late payment is worked out: after a sync no device has to choose between two of
// them. One that somebody changed by hand is theirs. A correction
// of an earlier version stands without a word about it on the account.
func TestOnlyACorrectionThatFollowsIsWorkedOut(t *testing.T) {
	workedOut := func(t *testing.T, f *kerneltest.Fixture, id string) bool {
		t.Helper()
		entries, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]auditlog.Entry, error) { return kernel.List(r, kernel.History) })
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(entries, func(a, b auditlog.Entry) int { return a.At.Compare(b.At) })
		for _, c := range entries[len(entries)-1].Changes {
			if c.Table == kernel.Transactions.Table() && c.ID == id {
				return c.WorkedOut
			}
		}
		t.Fatalf("the last command did not change %q", id)
		return false
	}
	for name, test := range map[string]struct {
		change  func(domain.Transaction) domain.Transaction // of the correction, or another entry
		earlier bool                                        // the correction is from an earlier version
		gone    bool                                        // the entry is deleted
		want    bool
	}{
		"a late payment":  {change: func(domain.Transaction) domain.Transaction { return spent }, want: true},
		"another amount":  {change: func(row domain.Transaction) domain.Transaction { row.Amount = usd(-30_00); return row }},
		"another day":     {change: func(row domain.Transaction) domain.Transaction { row.Date = day(8); return row }},
		"another account": {change: func(row domain.Transaction) domain.Transaction { row.AccountID = "savings"; return row }},
		"a late payment that is all of it": {change: func(domain.Transaction) domain.Transaction {
			all := spent
			all.Amount = usd(-20_00)
			return all
		}, want: true},
		"a late payment, earlier version": {change: func(domain.Transaction) domain.Transaction { return spent }, earlier: true, want: true},
		"deleted":                         {change: func(row domain.Transaction) domain.Transaction { return row }, gone: true},
		"deleted, earlier version":        {change: func(row domain.Transaction) domain.Transaction { return row }, earlier: true, gone: true},
	} {
		t.Run(name, func(t *testing.T) {
			f, _, row := said(t)
			if test.earlier {
				account := record(t, f, kernel.Accounts, "spare")
				account.SaidBalances = nil
				kerneltest.Seed(t, f, kernel.Accounts, account)
			}
			writes(t, f, kernel.Transactions, test.change(row), !test.gone)
			if got := workedOut(t, f, row.ID); got != test.want {
				t.Errorf("the correction is worked out: %v, want %v", got, test.want)
			}
			if test.change(row).ID == spent.ID && workedOut(t, f, spent.ID) {
				t.Error("the payment itself is worked out")
			}
		})
	}
}

// Undoing the deletion of a balance correction after an earlier payment arrived brings back the
// remembered balance rather than re-reading the unadjusted sum as a new balance.
func TestUndoDeletionOfCorrectionAfterEarlierPaymentKeepsSaidBalance(t *testing.T) {
	f, api, row := said(t)
	deleted := writes(t, f, kernel.Transactions, row, false)
	if _, there := saidOn(t, f, 5); there {
		t.Fatal("deleting the correction should clear what was said")
	}
	// An earlier payment arrives while the correction is gone.
	writes(t, f, kernel.Transactions, spent, true)
	balanceIs(t, api, 95_00)

	// Undoing the deletion restores the remembered $80.00 balance and adjusts the correction to -$15.00.
	if err := back(t, f, deleted.EntryID); err != nil {
		t.Fatal(err)
	}
	if minor, there := saidOn(t, f, 5); !there || minor != 80_00 {
		t.Errorf("after Undo the account remembers %d, %v, want 8000", minor, there)
	}
	balanceIs(t, api, 80_00)
	if got := correction(t, f).Amount; got != usd(-15_00) {
		t.Errorf("after Undo the correction is %v, want -1500 USD", got)
	}
}

// Moving a correction to another account clears what the original account remembered for that day;
// marking a regular entry as a checkpoint records a said balance; changing an entry's source on a
// same-day confirmation from manual to imported absorbs it into the correction.
func TestSameMoneyDetectsAccountSourceAndCheckpointChanges(t *testing.T) {
	t.Run("moved to another account", func(t *testing.T) {
		f, _, row := said(t)
		row.AccountID = "savings"
		writes(t, f, kernel.Transactions, row, true)
		if _, there := saidOn(t, f, 5); there {
			t.Error("the original account still remembers day 5 after its correction moved away")
		}
	})

	t.Run("source changed from manual to imported on a same-day confirmation", func(t *testing.T) {
		f, api := household(t, ruled)
		f.Clock.Set(day(5).Add(9 * time.Hour))
		if _, err := api.SetBalance(t.Context(), "spare", accounts.BalanceUpdate{EntryID: "said", Target: usd(80_00), Day: day(5)}); err != nil {
			t.Fatal(err)
		}
		// A manual entry added on day 5 after confirmation lowers the balance to $70.
		entry := domain.Transaction{ID: "later-manual", AccountID: "spare", Date: day(5), Payee: "Cafe", Amount: usd(-10_00), Source: domain.TxnSourceManual}
		writes(t, f, kernel.Transactions, entry, true)
		balanceIs(t, api, 70_00)
		// Changing only Source to imported treats it as a bank arrival already reflected in $80.
		entry.Source = domain.TxnSourceImported
		writes(t, f, kernel.Transactions, entry, true)
		balanceIs(t, api, 80_00)
	})

	t.Run("regular entry marked as checkpoint", func(t *testing.T) {
		f, _ := household(t, ruled)
		entry := domain.Transaction{ID: "plain", AccountID: "spare", Date: day(5), Payee: "Adj", Desc: "Manual check", Amount: usd(-20_00), Source: domain.TxnSourceManual}
		writes(t, f, kernel.Transactions, entry, true)
		if _, there := saidOn(t, f, 5); there {
			t.Fatal("set-up: plain entry should not create a said balance")
		}
		entry.BalanceCheckpointAt = day(5).Add(10 * time.Hour)
		writes(t, f, kernel.Transactions, entry, true)
		if minor, there := saidOn(t, f, 5); !there || minor != 80_00 {
			t.Errorf("marking checkpoint remembered %d, %v, want 8000", minor, there)
		}
	})
}

// A command that adds an earlier payment and shrinks the correction by the same amount keeps the
// remembered balance because the correction still fits what was said.
func TestACorrectionAdjustedTogetherWithAPaymentKeepsWhatWasSaid(t *testing.T) {
	f, api, row := said(t)
	row.Amount = usd(-15_00)
	f.Clock.Set(f.Now().Add(1))
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.both", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Transactions, spent); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Transactions, row)
	}}); err != nil {
		t.Fatal(err)
	}
	if minor, there := saidOn(t, f, 5); !there || minor != 80_00 {
		t.Errorf("the account remembers %d, %v, want 8000", minor, there)
	}
	balanceIs(t, api, 80_00)
}

// Moving an earlier payment onto the day of a balance that was confirmed on that day itself keeps
// the payment in that day's known entries rather than letting the correction absorb it.
func TestAnEntryMovedOntoASaidDayStaysKnownToThatDay(t *testing.T) {
	f, api := household(t, ruled)
	early := domain.Transaction{ID: "early", AccountID: "spare", Date: day(2), Payee: "Shop", Amount: usd(-10_00)}
	writes(t, f, kernel.Transactions, early, true)
	// Confirm on day 5 itself so Entered != nil and KnownTxnIDs tracks day-5 entries.
	f.Clock.Set(day(5).Add(9 * time.Hour))
	if _, err := api.SetBalance(t.Context(), "spare", accounts.BalanceUpdate{EntryID: "said", Target: usd(80_00), Day: day(5)}); err != nil {
		t.Fatal(err)
	}
	early.Date = day(5)
	writes(t, f, kernel.Transactions, early, true)
	sb, there := provisional.On(record(t, f, kernel.Accounts, "spare").SaidBalances, day(5))
	if !there || !slices.Contains(sb.KnownTxnIDs, "early") {
		t.Errorf("day 5 said balance = %+v (there=%v), want KnownTxnIDs to include early", sb, there)
	}
	balanceIs(t, api, 80_00)
}
