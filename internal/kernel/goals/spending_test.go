// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func withHooks(cfg *kernel.Config) { cfg.Reactions, cfg.Invariants = Reactions(), Invariants() }

func fixture(t *testing.T, all ...domain.Goal) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t, withHooks)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(200000)},
		domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: usd(500000)})
	kerneltest.Seed(t, f, kernel.Goals, all...)
	return f
}

func repairs(loose int64, set ...domain.GoalAllocation) domain.Goal {
	return domain.Goal{ID: "repairs", Name: "Car repairs", IsSinkingFund: true, CategoryID: "car",
		TargetAmount: usd(100000), CurrentAmount: usd(loose), Allocations: set}
}

func purchase(f *kerneltest.Fixture, id string, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", CategoryID: "car", Date: f.Today(), Amount: usd(-amount)}
}

func do(t *testing.T, f *kerneltest.Fixture, plan func(tx *kernel.Tx) error) (kernel.Receipt, error) {
	t.Helper()
	return f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan})
}

func put(t *testing.T, f *kerneltest.Fixture, transactions ...domain.Transaction) kernel.Receipt {
	t.Helper()
	receipt, err := do(t, f, func(tx *kernel.Tx) error {
		for _, txn := range transactions {
			if err := kernel.Put(tx, kernel.Transactions, txn); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func remove(t *testing.T, f *kerneltest.Fixture, id string) kernel.Receipt {
	t.Helper()
	receipt, err := do(t, f, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func stored(t *testing.T, f *kerneltest.Fixture, id string) domain.Goal {
	t.Helper()
	for _, g := range kerneltest.All(t, f, kernel.Goals) {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("there is no goal %q", id)
	return domain.Goal{}
}

// TestSpendingFollowsTheSpecification replays the events of formal/goals/Spending.tla.
func TestSpendingFollowsTheSpecification(t *testing.T) {
	f := fixture(t, repairs(50000))
	holds := func(what string, want int64) {
		t.Helper()
		if got := stored(t, f, "repairs").CurrentAmount; got != usd(want) {
			t.Errorf("%s: the fund holds %v, want %d", what, got, want)
		}
	}
	put(t, f, purchase(f, "a", 12000))
	second := put(t, f, purchase(f, "b", 12000))
	holds("the same repair typed in twice", 26000)
	remove(t, f, "b")
	holds("the copy is deleted", 38000)
	put(t, f, purchase(f, "a", 60000))
	holds("it cost more than there is", 0)
	other := purchase(f, "a", 60000)
	other.CategoryID = "food"
	moved := put(t, f, other)
	holds("it was food", 50000)
	if _, err := f.Undo(t.Context(), moved); err != nil {
		t.Fatal(err)
	}
	holds("undone", 0)
	remove(t, f, "a")
	holds("nothing is left", 50000)
	if _, err := f.Undo(t.Context(), second); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an undo of something that changed since: %v", err)
	}
	holds("a refused undo", 50000)
	if spent := stored(t, f, "repairs").Spent; spent != nil {
		t.Errorf("the fund remembers %v", spent)
	}
}

func TestAPurchaseAndItsFundAreSavedTogether(t *testing.T) {
	f := fixture(t, repairs(0, domain.GoalAllocation{AccountID: "checking", Amount: usd(5000)}))
	before := f.Store.Dump()
	failure := errors.New("the disk is full")
	f.Store.FailCommits(failure)
	if _, err := do(t, f, func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Transactions, purchase(f, "a", 100)) }); !errors.Is(err, failure) {
		t.Fatalf("got %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a failed commit changed something")
	}
	f.Store.FailCommits(nil)
	receipt := put(t, f, purchase(f, "a", 100))
	if len(receipt.Changes) != 2 || stored(t, f, "repairs").Allocations[0].Amount != usd(4900) {
		t.Errorf("%d changes, %v", len(receipt.Changes), stored(t, f, "repairs").Allocations)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo did not restore the household: %v", err)
	}
}

func TestTheHouseholdHearsWhatWasLeftOut(t *testing.T) {
	fund := repairs(0, domain.GoalAllocation{AccountID: "euro", Amount: money.New(5000, "EUR")})
	f := fixture(t, fund)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "euro", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(9000, "EUR")})
	receipt := put(t, f, purchase(f, "a", 100), purchase(f, "b", 100))
	if want := []kernel.Notice{{Code: NoticeSpendingRate, Args: []any{"Car repairs", "EUR"}}}; !reflect.DeepEqual(receipt.Notices, want) {
		t.Errorf("without a rate: %v", receipt.Notices)
	}
	if got := stored(t, f, "repairs").Allocations; !reflect.DeepEqual(got, fund.Allocations) {
		t.Errorf("the fund holds %v", got)
	}
	kerneltest.Seed(t, f, kernel.Transactions, purchase(f, "old", 100))
	receipt = remove(t, f, "old")
	if want := []kernel.Notice{{Code: NoticeSpendingUnrecorded, Args: []any{"Car repairs"}}}; !reflect.DeepEqual(receipt.Notices, want) {
		t.Errorf("without a record: %v", receipt.Notices)
	}
}

func TestPurchasesWithoutAFund(t *testing.T) {
	f := fixture(t, domain.Goal{ID: "trip", Name: "Trip", CategoryID: "car", TargetAmount: usd(1000), CurrentAmount: usd(500)})
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	if receipt := put(t, f, purchase(f, "a", 100)); len(receipt.Changes) != 1 {
		t.Errorf("%d changes", len(receipt.Changes))
	}
}
